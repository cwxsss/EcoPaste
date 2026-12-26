//go:build windows

package windows

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"runtime"
	"slices"
	"testing"
)

func preserveClipboardText(t *testing.T) *int {
	t.Helper()
	// Only plain text can be restored faithfully after a live round trip.
	var previous string
	var sequence int
	empty := true
	if err := withClipboardOpen(func() error {
		for format, _, _ := enumClipboard.Call(0); format != 0; format, _, _ = enumClipboard.Call(format) {
			empty = false
			switch format {
			case cfText, 7, cfUnicodeText, 16: // text, OEM text, Unicode text, locale
			default:
				t.Skip("clipboard contains non-text formats")
			}
		}
		if !empty {
			raw, ok := clipboardBytes(cfUnicodeText)
			if !ok || len(raw) == 0 {
				t.Skip("clipboard text cannot be saved")
			}
			previous = decodeUTF16Z(raw)
			if previous == "" {
				t.Skip("empty text cannot be restored")
			}
		}
		sequence = PasteboardChangeCount()
		return nil
	}); err != nil {
		t.Skipf("clipboard unavailable: %v", err)
	}
	t.Cleanup(func() {
		if PasteboardChangeCount() != sequence {
			return
		}
		if !empty {
			if err := WritePasteboard(WriteContent{Text: previous}); err != nil {
				t.Errorf("restore clipboard: %v", err)
			}
			return
		}
		if err := withClipboardOpen(func() error {
			if ok, _, err := emptyClipboard.Call(); ok == 0 {
				return err
			}
			return nil
		}); err != nil {
			t.Errorf("clear clipboard: %v", err)
		}
	})
	return &sequence
}

func TestClipboardRoundTrip(t *testing.T) {
	sequence := preserveClipboardText(t)
	roundTrip := func(content WriteContent) Reading {
		t.Helper()
		if PasteboardChangeCount() != *sequence {
			t.Skip("another application changed the clipboard")
		}
		if err := WritePasteboard(content); err != nil {
			t.Fatal(err)
		}
		*sequence = PasteboardChangeCount()
		got, err := ReadPasteboard()
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	const text = "EcoPaste clipboard round trip ✓"
	if got := roundTrip(WriteContent{Text: text}); got.Text != text {
		t.Fatal("clipboard text mismatch")
	}
	var encoded bytes.Buffer
	source := image.NewNRGBA(image.Rect(0, 0, 4, 3))
	source.SetNRGBA(1, 1, color.NRGBA{R: 12, G: 34, B: 56, A: 255})
	if err := png.Encode(&encoded, source); err != nil {
		t.Fatal(err)
	}
	if got := roundTrip(WriteContent{ImagePNG: encoded.Bytes()}); !bytes.Equal(got.PNG, encoded.Bytes()) {
		t.Fatal("clipboard PNG mismatch")
	}
	files := []string{`C:\notes\a.txt`, `C:\文档\报告.docx`}
	if got := roundTrip(WriteContent{Files: files}); !slices.Equal(got.Files, files) {
		t.Fatal("clipboard file list mismatch")
	}
}

func TestClipboardOwnerThreadAndReleaseOnError(t *testing.T) {
	previous := runtime.GOMAXPROCS(1)
	defer runtime.GOMAXPROCS(previous)
	threadID := kernel32.NewProc("GetCurrentThreadId")
	failure := errors.New("interrupted clipboard operation")
	err := withClipboardOpen(func() error {
		owner, _, _ := threadID.Call()
		// Park another goroutine on the next available thread. Without
		// pinning, it can take our thread while we wait for it to start.
		ready, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
		go func() {
			runtime.LockOSThread()
			close(ready)
			<-release
			runtime.UnlockOSThread()
			close(done)
		}()
		<-ready
		current, _, _ := threadID.Call()
		close(release)
		<-done
		if current != owner {
			t.Fatal("clipboard owner thread changed during access")
		}
		return failure
	})
	if !errors.Is(err, failure) {
		t.Fatalf("clipboard operation returned %v, want callback error", err)
	}
	if err := withClipboardOpen(func() error { return nil }); err != nil {
		t.Fatalf("clipboard still locked after error: %v", err)
	}
}
