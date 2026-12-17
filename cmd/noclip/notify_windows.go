package main

import (
	"os"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Layout of NOTIFYICONDATAW. uTimeout and uVersion share a union.
type trayNotice struct {
	Size               uint32
	Wnd                windows.Handle
	ID, Flags, Message uint32
	Icon               windows.Handle
	Tip                [128]uint16
	State, StateMask   uint32
	Info               [256]uint16
	Version            uint32
	Title              [64]uint16
	InfoFlags          uint32
	Guid               windows.GUID
	Balloon            windows.Handle
}

// fyne.io/systray v1.12.2 uses SystrayClass and icon ID 100.
// Restrict the lookup to this process before modifying the existing icon.
func trayWindow() uintptr {
	find := user.NewProc("FindWindowExW")
	pidOf := user.NewProc("GetWindowThreadProcessId")
	class := utf("SystrayClass")
	var h uintptr
	for {
		h, _, _ = find.Call(0, h, uintptr(unsafe.Pointer(class)), 0)
		if h == 0 {
			return 0
		}
		var pid uint32
		pidOf.Call(h, uintptr(unsafe.Pointer(&pid)))
		if pid == uint32(os.Getpid()) {
			return h
		}
	}
}
func makeNotice(h uintptr, body string) trayNotice {
	n := trayNotice{Wnd: windows.Handle(h), ID: 100, Flags: 0x10, InfoFlags: 1 | 0x80}
	n.Size = uint32(unsafe.Sizeof(n))
	copy(n.Title[:], syscall.StringToUTF16("NoClip"))
	copy(n.Info[:], syscall.StringToUTF16(body))
	return n
}
func desktopNotice(body string) {
	h := trayWindow()
	if h == 0 {
		return
	}
	n := makeNotice(h, body)
	if icon := appIcon(false); icon != 0 {
		n.Icon = windows.Handle(icon)
		n.Balloon = windows.Handle(appIcon(true))
		n.InfoFlags = 4 | 0x80 // NIIF_USER | NIIF_RESPECT_QUIET_TIME
	}
	windows.NewLazySystemDLL("shell32.dll").NewProc("Shell_NotifyIconW").Call(1, uintptr(unsafe.Pointer(&n)))
}
