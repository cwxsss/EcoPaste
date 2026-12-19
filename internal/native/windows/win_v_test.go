//go:build windows

package windows

import (
	"math"
	"testing"
)

func TestIsWinVRepeatHandlesMissingKeyUpAndWraparound(t *testing.T) {
	if isWinVRepeat(false, 0, 0) {
		t.Fatal("first press must not be treated as repeat")
	}
	if !isWinVRepeat(true, 10, 1010) {
		t.Fatal("press within gap should be treated as repeat")
	}
	if isWinVRepeat(true, 10, 10+winVRepeatGapMs) {
		t.Fatal("press at or beyond gap should recover from missed key-up")
	}
	if !isWinVRepeat(true, math.MaxUint32-5, 10) {
		t.Fatal("wrapped tick within gap should be treated as repeat")
	}
	if isWinVRepeat(true, math.MaxUint32-5, 2000) {
		t.Fatal("wrapped tick beyond gap should not be treated as repeat")
	}
}

func TestControlHeldForWindowsIgnoresEmptyHandles(t *testing.T) {
	if ControlHeldForWindows() {
		t.Fatal("empty handle list must return false")
	}
	if ControlHeldForWindows(0, 0) {
		t.Fatal("zero handles must return false")
	}
}
