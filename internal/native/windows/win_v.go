//go:build windows

package windows

import (
	"encoding/binary"
	"log/slog"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"
)

const (
	winVVirtualKey    uint32  = 0x56
	winVDummyKey      uint16  = 0xE8
	winVInjectedTag   uintptr = 0x45435056 // "ECPV"
	winVRehookTimerMs uintptr = 10000
	winVRepeatGapMs   uint32  = 1500

	winVVKLeftWin      uintptr = 0x5B
	winVVKRightWin     uintptr = 0x5C
	winVWHKeyboardLL   int32   = 13
	winVWMKeyDown      uintptr = 0x0100
	winVWMKeyUp        uintptr = 0x0101
	winVWMSysKeyDown   uintptr = 0x0104
	winVWMSysKeyUp     uintptr = 0x0105
	winVWMApp          uintptr = 0x8000
	winVWMTimer        uintptr = 0x0113
	winVInputKeyboard  uint32  = 1
	winVKeyEventFKeyUp uint32  = 0x0002
)

var (
	winVSetTimer   = user32.NewProc("SetTimer")
	winVKillTimer  = user32.NewProc("KillTimer")
	winVHookProcCB = syscall.NewCallback(winVKeyboardHookProc)

	winVEnabled     atomic.Bool
	winVSuspended   atomic.Bool
	winVHasLastDown atomic.Bool
	winVLastDownMs  atomic.Uint32

	winVMu       sync.Mutex
	winVThreadID uint32
	winVOnToggle func()
)

type winVKbdLLHookStruct struct {
	vkCode      uint32
	scanCode    uint32
	flags       uint32
	time        uint32
	dwExtraInfo uintptr
}

type winVMsg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      panelPoint
}

// SetWinVHook installs or removes the low-level Win+V hook. Calling it
// repeatedly with the same state is idempotent.
func SetWinVHook(enabled bool, onToggle func()) {
	winVMu.Lock()
	if onToggle != nil {
		winVOnToggle = onToggle
	}
	winVMu.Unlock()

	if enabled {
		enableWinVHook()
		return
	}
	disableWinVHook()
}

// SuspendWinVHook temporarily pauses interception (for example while recording
// a shortcut in settings) without tearing down the hook thread.
func SuspendWinVHook(suspended bool) {
	winVSuspended.Store(suspended)
	if suspended {
		winVHasLastDown.Store(false)
	}
}

func enableWinVHook() {
	winVEnabled.Store(true)

	winVMu.Lock()
	if winVThreadID != 0 {
		winVMu.Unlock()
		return
	}
	// Reserve the worker slot so rapid toggles do not spawn duplicate threads.
	winVThreadID = ^uint32(0)
	winVMu.Unlock()

	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		winVMu.Lock()
		if !winVEnabled.Load() {
			winVThreadID = 0
			winVMu.Unlock()
			return
		}
		timerID, _, _ := winVSetTimer.Call(0, 0, winVRehookTimerMs, 0)
		hook := winVRehook(0)
		if timerID == 0 && hook == 0 {
			winVThreadID = 0
			winVMu.Unlock()
			return
		}
		tid, _, _ := getCurrentThreadIdPanel.Call()
		winVThreadID = uint32(tid)
		winVMu.Unlock()

		var msg winVMsg
		for {
			ret, _, _ := getMessagePanel.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
			quit := int32(ret) <= 0
			if quit || !winVEnabled.Load() {
				winVMu.Lock()
				if quit || !winVEnabled.Load() {
					if timerID != 0 {
						winVKillTimer.Call(0, timerID)
					}
					if hook != 0 {
						unhookWindowsHookExPanel.Call(hook)
					}
					winVThreadID = 0
					winVHasLastDown.Store(false)
					winVMu.Unlock()
					return
				}
				winVMu.Unlock()
			}
			if uintptr(msg.message) == winVWMTimer && msg.wParam == timerID {
				hook = winVRehook(hook)
			}
		}
	}()
}

func disableWinVHook() {
	winVEnabled.Store(false)
	winVHasLastDown.Store(false)

	winVMu.Lock()
	tid := winVThreadID
	winVMu.Unlock()
	if tid != 0 && tid != ^uint32(0) {
		postThreadMessagePanel.Call(uintptr(tid), winVWMApp, 0, 0)
	}
}

// winVRehook installs the new hook before removing the old one so no keypress
// slips through during periodic refresh after LowLevelHooksTimeout drops.
func winVRehook(old uintptr) uintptr {
	hook, _, err := setWindowsHookExPanel.Call(uintptr(winVWHKeyboardLL), winVHookProcCB, 0, 0)
	if hook == 0 {
		slog.Warn("reinstall win+v keyboard hook", "module", "native.windows", "error", err)
		return old
	}
	if old != 0 {
		unhookWindowsHookExPanel.Call(old)
	}
	return hook
}

func winVKeyboardHookProc(code int32, wParam, lParam uintptr) uintptr {
	if code < 0 || !winVEnabled.Load() || winVSuspended.Load() || lParam == 0 {
		ret, _, _ := callNextHookExPanel.Call(0, uintptr(code), wParam, lParam)
		return ret
	}

	kbd := (*winVKbdLLHookStruct)(hookPointer(lParam))
	if kbd.dwExtraInfo == winVInjectedTag || kbd.vkCode != winVVirtualKey {
		ret, _, _ := callNextHookExPanel.Call(0, uintptr(code), wParam, lParam)
		return ret
	}

	if wParam == winVWMKeyDown || wParam == winVWMSysKeyDown {
		left, _, _ := getAsyncKeyState.Call(winVVKLeftWin)
		right, _, _ := getAsyncKeyState.Call(winVVKRightWin)
		if left&keyDownMask == 0 && right&keyDownMask == 0 {
			winVHasLastDown.Store(false)
			ret, _, _ := callNextHookExPanel.Call(0, uintptr(code), wParam, lParam)
			return ret
		}

		hadPrev := winVHasLastDown.Swap(true)
		prevMs := winVLastDownMs.Swap(kbd.time)
		if isWinVRepeat(hadPrev, prevMs, kbd.time) {
			return 1
		}

		suppressStartMenuForWinV()
		winVMu.Lock()
		callback := winVOnToggle
		winVMu.Unlock()
		if callback != nil {
			go callback()
		}
		return 1
	}

	if (wParam == winVWMKeyUp || wParam == winVWMSysKeyUp) && winVHasLastDown.Swap(false) {
		return 1
	}

	ret, _, _ := callNextHookExPanel.Call(0, uintptr(code), wParam, lParam)
	return ret
}

// isWinVRepeat distinguishes auto-repeat from a fresh press after a missed
// key-up (for example across lock screen or UAC), handling 32-bit tick wrap.
func isWinVRepeat(hasPrevious bool, previousMs, nowMs uint32) bool {
	if !hasPrevious {
		return false
	}
	return nowMs-previousMs < winVRepeatGapMs
}

func suppressStartMenuForWinV() {
	events := []struct {
		vk    uint16
		flags uint32
	}{
		{winVDummyKey, 0},
		{winVDummyKey, winVKeyEventFKeyUp},
	}
	size := inputSize()
	buf := make([]byte, size*len(events))
	unionOffset := 4
	extraOffset := 16
	if size == 40 {
		unionOffset = 8
		extraOffset = 24
	}
	for i, event := range events {
		record := buf[i*size : (i+1)*size]
		binary.LittleEndian.PutUint32(record[0:4], winVInputKeyboard)
		binary.LittleEndian.PutUint16(record[unionOffset:unionOffset+2], event.vk)
		binary.LittleEndian.PutUint32(record[unionOffset+4:unionOffset+8], event.flags)
		if size == 40 {
			binary.LittleEndian.PutUint64(record[extraOffset:extraOffset+8], uint64(winVInjectedTag))
		} else {
			binary.LittleEndian.PutUint32(record[extraOffset:extraOffset+4], uint32(winVInjectedTag))
		}
	}
	sent, _, _ := sendInputPanel.Call(
		uintptr(len(events)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(size),
	)
	if sent != uintptr(len(events)) {
		slog.Warn("inject win+v start-menu suppress key", "module", "native.windows", "sent", sent)
	}
}
