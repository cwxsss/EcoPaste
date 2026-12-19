//go:build windows

package windows

var getAsyncKeyState = user32.NewProc("GetAsyncKeyState")

const keyDownMask = 0x8000

// ControlHeld reports whether either Control key is down.
func ControlHeld() bool {
	state, _, _ := getAsyncKeyState.Call(vkControl)
	return state&keyDownMask != 0
}

// ControlHeldForWindows reports whether Control is down while one of the
// specified windows owns the OS foreground focus. This prevents Ctrl hints
// from activating globally while the user is typing in another application.
func ControlHeldForWindows(handles ...uintptr) bool {
	fg := ForegroundWindow()
	if fg == 0 {
		return false
	}
	for _, hwnd := range handles {
		if hwnd != 0 && fg == hwnd {
			return ControlHeld()
		}
	}
	return false
}
