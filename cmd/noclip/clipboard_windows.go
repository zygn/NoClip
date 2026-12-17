package main

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type winClip struct{}

func systemClipboard() (clipboard, error) {
	// This session-local handle lives until process exit.
	_, err := windows.CreateMutex(nil, false, utf("Local\\NoClip-Tray-v1"))
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		return nil, errors.New("이미 실행 중입니다. 알림 영역을 확인하세요.")
	}
	if err != nil {
		return nil, err
	}
	return winClip{}, nil
}

var (
	user       = windows.NewLazySystemDLL("user32.dll")
	kernel     = windows.NewLazySystemDLL("kernel32.dll")
	queryDrop  = windows.NewLazySystemDLL("shell32.dll").NewProc("DragQueryFileW")
	copyMemory = kernel.NewProc("RtlMoveMemory")
	errWin     = errors.New("Windows clipboard operation failed")
)

func markDownload(path string) error {
	return os.WriteFile(path+":Zone.Identifier", []byte("[ZoneTransfer]\r\nZoneId=3\r\n"), 0600)
}

func utf(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }
func format(s string) uintptr {
	id, _, _ := user.NewProc("RegisterClipboardFormatW").Call(uintptr(unsafe.Pointer(utf(s))))
	return id
}
func makeWindow() uintptr {
	// A message-only STATIC window, created and destroyed on the same thread.
	h, _, _ := user.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(utf("STATIC"))), 0, 0, 0, 0, 0, 0, ^uintptr(2), 0, 0, 0)
	return h
}
func (winClip) Watch(ctx context.Context, out chan<- struct{}) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	h := makeWindow()
	if h == 0 {
		return errWin
	}
	defer user.NewProc("DestroyWindow").Call(h)
	ok, _, _ := user.NewProc("AddClipboardFormatListener").Call(h)
	if ok == 0 {
		return errWin
	}
	defer user.NewProc("RemoveClipboardFormatListener").Call(h)
	stop := context.AfterFunc(ctx, func() { user.NewProc("PostMessageW").Call(h, 0x8001, 0, 0) })
	defer stop()
	var msg struct {
		hwnd uintptr
		id   uint32
		w, l uintptr
		t    uint32
		x, y int32
		priv uint32
	}
	get := user.NewProc("GetMessageW")
	dispatch := user.NewProc("DispatchMessageW")
	for ctx.Err() == nil {
		result, _, _ := get.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(result) <= 0 {
			return errWin
		}
		if msg.id == 0x8001 {
			break
		}
		if msg.id == 0x31d {
			notify(out)
		} // WM_CLIPBOARDUPDATE
		dispatch.Call(uintptr(unsafe.Pointer(&msg)))
	}
	return ctx.Err()
}

func withClipboard(fn func() error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	h := makeWindow()
	if h == 0 {
		return errWin
	}
	defer user.NewProc("DestroyWindow").Call(h)
	for i := 0; i < 12; i++ {
		ok, _, _ := user.NewProc("OpenClipboard").Call(h)
		if ok != 0 {
			defer user.NewProc("CloseClipboard").Call()
			return fn()
		}
		time.Sleep(12 * time.Millisecond)
	}
	return errWin
}
func available(id uintptr) bool {
	ok, _, _ := user.NewProc("IsClipboardFormatAvailable").Call(id)
	return id != 0 && ok != 0
}
func data(id uintptr) uintptr {
	h, _, _ := user.NewProc("GetClipboardData").Call(id)
	return h
}
func block(id, limit uintptr) []byte {
	h := data(id)
	n, _, _ := kernel.NewProc("GlobalSize").Call(h)
	if n == 0 || n > limit {
		return nil
	}
	ptr, _, _ := kernel.NewProc("GlobalLock").Call(h)
	if ptr == 0 {
		return nil
	}
	defer kernel.NewProc("GlobalUnlock").Call(h)
	b := make([]byte, n)
	copyMemory.Call(uintptr(unsafe.Pointer(&b[0])), ptr, n)
	return b
}

const cfText, cfFiles = 13, 15

func (winClip) Read() (v value, err error) {
	err = withClipboard(func() error {
		if available(format("ExcludeClipboardContentFromMonitorProcessing")) {
			return errSkip
		}
		for _, name := range []string{"CanIncludeInClipboardHistory", "CanUploadToCloudClipboard"} {
			id := format(name)
			if available(id) {
				b := block(id, 256)
				if len(b) < 4 || binary.LittleEndian.Uint32(b) == 0 {
					return errSkip
				}
			}
		}
		if available(cfFiles) {
			effect := block(format("Preferred DropEffect"), 256)
			if len(effect) >= 4 && binary.LittleEndian.Uint32(effect)&2 != 0 {
				return errSkip
			}
			h := data(cfFiles)
			if h == 0 {
				return errWin
			}
			return readPaths(h, &v)
		}
		if !available(cfText) {
			return errSkip
		}
		b := block(cfText, 4*maxText+256)
		if len(b) < 2 {
			return errSkip
		}
		v.text = syscall.UTF16ToString(unsafe.Slice((*uint16)(unsafe.Pointer(&b[0])), len(b)/2))
		return nil
	})
	return
}

func readPaths(h uintptr, v *value) error {
	count, _, _ := queryDrop.Call(h, 0xffffffff, 0, 0)
	if count == 0 || count > maxFiles {
		return errFiles
	}
	for i := uintptr(0); i < count; i++ {
		n, _, _ := queryDrop.Call(h, i, 0, 0)
		if n == 0 || n > 32767 {
			return errFiles
		}
		buf := make([]uint16, n+1)
		got, _, _ := queryDrop.Call(h, i, uintptr(unsafe.Pointer(&buf[0])), n+1)
		if got != n {
			return errFiles
		}
		v.paths = append(v.paths, syscall.UTF16ToString(buf))
	}

	return nil
}

func allocBlock(b []byte) (uintptr, error) {
	h, _, _ := kernel.NewProc("GlobalAlloc").Call(0x42, uintptr(len(b)))
	if h == 0 {
		return 0, errWin
	}
	ptr, _, _ := kernel.NewProc("GlobalLock").Call(h)
	if ptr != 0 {
		copyMemory.Call(ptr, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
		kernel.NewProc("GlobalUnlock").Call(h)
		return h, nil
	}
	kernel.NewProc("GlobalFree").Call(h)
	return 0, errWin
}
func put(id uintptr, b []byte) error {
	h, err := allocBlock(b)
	if err != nil {
		return err
	}
	ok, _, _ := user.NewProc("SetClipboardData").Call(id, h)
	if ok != 0 {
		return nil
	}
	kernel.NewProc("GlobalFree").Call(h)
	return errWin
}
func packWin(v value) ([]byte, error) {
	var b []byte
	if len(v.paths) > 0 {
		b = make([]byte, 20) // DROPFILES
		binary.LittleEndian.PutUint32(b, 20)
		binary.LittleEndian.PutUint32(b[16:], 1) // fWide
		for _, path := range v.paths {
			units, err := syscall.UTF16FromString(path)
			if err != nil {
				return nil, err
			}
			for _, x := range units {
				b = binary.LittleEndian.AppendUint16(b, x)
			}
		}
		b = append(b, 0, 0) // double-NUL terminated list
	} else {
		units, err := syscall.UTF16FromString(strings.ReplaceAll(v.text, "\n", "\r\n"))
		if err != nil {
			return nil, err
		}
		for _, x := range units {
			b = binary.LittleEndian.AppendUint16(b, x)
		}
	}
	return b, nil
}
func (winClip) Write(v value) error {
	b, err := packWin(v)
	if err != nil {
		return err
	}
	return withClipboard(func() error {
		ok, _, _ := user.NewProc("EmptyClipboard").Call()
		if ok == 0 {
			return errWin
		}
		if len(v.paths) > 0 {
			if err := put(cfFiles, b); err != nil {
				return err
			}
			return put(format("Preferred DropEffect"), []byte{1, 0, 0, 0}) // COPY
		}
		return put(cfText, b)
	})
}
