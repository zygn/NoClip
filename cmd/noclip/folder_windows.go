package main

import (
	"context"
	"os"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var folderDialogMu sync.Mutex

// A shell picker can outlive IFileDialog.Close when the shell runs it on
// a different thread. On pause or disconnect, also post IDCANCEL to our
// own matching dialog. Serialize pickers so a retry cannot cancel a new one.
func guardFolderDialog(ctx context.Context, title string) func() {
	folderDialogMu.Lock()
	closed, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		select {
		case <-closed:
			return
		case <-ctx.Done():
		}
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-closed:
				return
			case <-ticker.C:
				var h uintptr
				for {
					h, _, _ = user.NewProc("FindWindowExW").Call(0, h, uintptr(unsafe.Pointer(utf("#32770"))), uintptr(unsafe.Pointer(utf(title))))
					if h == 0 {
						break
					}
					var pid uint32
					user.NewProc("GetWindowThreadProcessId").Call(h, uintptr(unsafe.Pointer(&pid)))
					if pid == uint32(os.Getpid()) {
						user.NewProc("PostMessageW").Call(h, 0x111, idCancel, 0)
						break
					}
				}
			}
		}
	}()
	return func() { close(closed); <-done; folderDialogMu.Unlock() }
}

func renameFolder(from, to string) error {
	return windows.MoveFile(utf(from), utf(to))
}
