package main

import (
	"runtime"
	"testing"
)

// Exercise real controls in an invisible window. No user preferences or
// clipboard data are accessed.
func TestWindowsLimitForm(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	prev := limits{Count: 37, MiB: 1001}
	h, err := newLimitWindow(prev)
	if err != nil {
		t.Fatal(err)
	}
	defer user.NewProc("DestroyWindow").Call(h)
	for _, which := range []uintptr{0, 1} {
		if ico, _, _ := sendWin.Call(h, 0x7f, which, 0); ico == 0 {
			t.Fatal("missing NoClip window icon", which)
		}
	}
	if n := formValues(h); n != prev {
		t.Fatal("original value changed", n)
	}
	for _, row := range []struct {
		id    uintptr
		steps []int
	}{{idCountSlider, countSteps}, {idSizeSlider, sizeSteps}} {
		bar := item(h, row.id)
		end, _, _ := sendWin.Call(bar, 0x402, 0, 0)
		if end != uintptr(len(row.steps)-1) {
			t.Fatal("bad slider range", row.id, end)
		}
		sendWin.Call(bar, 0x405, 1, end)
		sendWin.Call(h, 0x114, 5, bar)
	}
	if n := formValues(h); n.Count != maxFiles || n.MiB != maxMiB {
		t.Fatal("slider to entry", n)
	}
	setField(h, idCount, "101")
	setField(h, idMiB, "2048")
	pos, _, _ := sendWin.Call(item(h, idSizeSlider), 0x400, 0, 0)
	if n := formValues(h); n.Count != 101 || n.MiB != 2048 || sizeSteps[pos] != 2048 {
		t.Fatal("entry to slider", n)
	}
	setField(h, idMiB, "0")
	enabled, _, _ := user.NewProc("IsWindowEnabled").Call(item(h, idSave))
	if enabled != 0 {
		t.Fatal("saved invalid input")
	}
	sendWin.Call(h, 0x111, idReset, 0)
	if n := formValues(h); n != defaults() {
		t.Fatal("reset", n)
	}
	enabled, _, _ = user.NewProc("IsWindowEnabled").Call(item(h, idSave))
	if enabled == 0 {
		t.Fatal("cannot save valid values")
	}
}
