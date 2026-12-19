//go:build windows

package desktopapp

import (
	"log/slog"
	"sync"

	"github.com/ayangweb/EcoPaste/internal/desktopui"
	nativewindows "github.com/ayangweb/EcoPaste/internal/native/windows"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
)

// fillClipboardPanel opens the main card window and its capsule child as
// focusable NSGo panels so Ctrl, Space, and other shortcuts only take effect
// while the clipboard window owns foreground focus. The capsule is bound to the
// main window natively (owned popup), since PanelOptions has no parent option.
func fillClipboardPanel(app *core.Scope, model desktopui.Model, handles *panelHandles) {
	mainView, capsuleView, blankListDrag := desktopui.ClipboardPanelWindows(model)
	binder := &panelWindowBinding{blankDrag: blankListDrag}
	options := func(width, height core.Points) desktop.PanelOptions {
		return desktop.PanelOptions{
			Width:       width,
			Height:      height,
			Transparent: true,
			NoAnimation: true,
			NoActivate:  false,
		}
	}
	handles.main = desktop.OpenPanel(app, options(core.Points(desktopui.PanelMainWidth), core.Points(desktopui.PanelMainHeight)), func(cx *core.Scope) core.Node {
		handles.mainScope = cx
		binder.watch(cx, false)
		return mainView(cx)
	})
	if handles.main == nil {
		return
	}
	handles.capsule = desktop.OpenPanel(app, options(core.Points(desktopui.PanelCapsuleWidth), core.Points(desktopui.PanelCapsuleHeight)), func(cx *core.Scope) core.Node {
		handles.capsuleScope = cx
		binder.watch(cx, true)
		return capsuleView(cx)
	})
}

func preparePanelShow(handles *panelHandles) {
	if handles == nil {
		return
	}
	if handles.mainScope != nil {
		desktop.SetWindowLevel(handles.mainScope, desktop.WindowLevelFloating)
	}
	if handles.capsuleScope != nil {
		desktop.SetWindowLevel(handles.capsuleScope, desktop.WindowLevelFloating)
	}
}

type panelWindowBinding struct {
	mu        sync.Mutex
	owner     uintptr
	capsule   uintptr
	blankDrag func(x, y float64) bool
	bound     bool
}

func (b *panelWindowBinding) watch(cx *core.Scope, capsule bool) {
	cx.Effect(func() {
		handle, ok := desktop.NativeWindow(cx)
		if !ok || handle.Kind != desktop.NativeHandleWin32 || handle.Handle == 0 {
			return
		}
		b.attach(uintptr(handle.Handle), capsule)
	})
}

func (b *panelWindowBinding) attach(hwnd uintptr, capsule bool) {
	b.mu.Lock()
	if capsule {
		b.capsule = hwnd
	} else {
		b.owner = hwnd
	}
	ready := b.owner != 0 && b.capsule != 0 && !b.bound
	owner, child := b.owner, b.capsule
	if ready {
		b.bound = true
	}
	b.mu.Unlock()
	if !ready {
		return
	}
	if err := nativewindows.BindPanelWindows(owner, child, b.blankDrag); err != nil {
		slog.Error("bind panel windows", "module", "desktopapp.panel", "error", err)
	}
}

// windowsPanelFocusHost records the previously focused application window and
// child edit control before showing the focusable clipboard panel, then
// restores focus when hiding or pasting. ControlHeld is gated on foreground
// ownership so Ctrl hints and shortcuts never react globally.
type windowsPanelFocusHost struct {
	mu          sync.Mutex
	target      uintptr
	targetFocus uintptr
	mainHWND    uintptr
	capsuleHWND uintptr
}

func newWindowsPanelFocusHost() *windowsPanelFocusHost {
	return &windowsPanelFocusHost{}
}

func panelNativeHandle(panel *desktop.Window) uintptr {
	if panel == nil {
		return 0
	}
	handle, ok := panel.NativeHandle()
	if !ok || handle.Kind != desktop.NativeHandleWin32 || handle.Handle == 0 {
		return 0
	}
	return uintptr(handle.Handle)
}

func (h *windowsPanelFocusHost) setHandles(handles *panelHandles) {
	if handles == nil {
		return
	}
	h.mu.Lock()
	if hwnd := panelNativeHandle(handles.main); hwnd != 0 {
		h.mainHWND = hwnd
	}
	if hwnd := panelNativeHandle(handles.capsule); hwnd != 0 {
		h.capsuleHWND = hwnd
	}
	h.mu.Unlock()
}

func (h *windowsPanelFocusHost) controlHeld() bool {
	h.mu.Lock()
	mainHWND, capsuleHWND := h.mainHWND, h.capsuleHWND
	h.mu.Unlock()
	return nativewindows.ControlHeldForWindows(mainHWND, capsuleHWND)
}

func (h *windowsPanelFocusHost) beforeReveal(panel *desktop.Window) {
	hwnd := panelNativeHandle(panel)
	h.mu.Lock()
	if hwnd != 0 {
		h.mainHWND = hwnd
	}
	capsuleHWND := h.capsuleHWND
	h.mu.Unlock()

	foreground := nativewindows.ForegroundWindow()
	if foreground == 0 || foreground == hwnd || foreground == capsuleHWND {
		return
	}
	focus := nativewindows.FocusedWindowOf(foreground)
	h.mu.Lock()
	h.target = foreground
	h.targetFocus = focus
	h.mu.Unlock()
}

func (h *windowsPanelFocusHost) shown(_ *core.Scope, panel *desktop.Window, _ *core.Signal[bool]) {
	if hwnd := panelNativeHandle(panel); hwnd != 0 {
		h.mu.Lock()
		h.mainHWND = hwnd
		h.mu.Unlock()
		nativewindows.ActivateWindow(hwnd)
	}
	if panel != nil {
		panel.Focus()
	}
}

func (h *windowsPanelFocusHost) reshown(_ *core.Scope, panel *desktop.Window, _ *core.Signal[bool]) {
	if hwnd := panelNativeHandle(panel); hwnd != 0 {
		h.mu.Lock()
		h.mainHWND = hwnd
		h.mu.Unlock()
		nativewindows.ActivateWindow(hwnd)
	}
	if panel != nil {
		panel.Focus()
	}
}

func (h *windowsPanelFocusHost) beforeHide(_ *desktop.Window) {}

func (h *windowsPanelFocusHost) restorePasteTarget() bool {
	h.mu.Lock()
	target, focus, mainHWND, capsuleHWND := h.target, h.targetFocus, h.mainHWND, h.capsuleHWND
	h.mu.Unlock()
	return nativewindows.RestoreTargetFocus(target, focus, mainHWND, capsuleHWND)
}

func (h *windowsPanelFocusHost) afterHide() {
	h.restorePasteTarget()
}
