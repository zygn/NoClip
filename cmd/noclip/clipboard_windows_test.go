package main

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"unsafe"

	"github.com/zygn/NoClip/assets"
)

func TestTrayIconLoading(t *testing.T) {
	path := filepath.Join(t.TempDir(), "NoClip.ico")
	for _, sharing := range []bool{false, true} {
		if err := os.WriteFile(path, assets.TrayIconFor(sharing), 0600); err != nil {
			t.Fatal(err)
		}
		// Use the same flags as systray, without creating a tray window.
		h, _, err := user.NewProc("LoadImageW").Call(0, uintptr(unsafe.Pointer(utf(path))), 1, 0, 0, 0x10|0x40)
		if h == 0 {
			t.Fatal("LoadImageW", sharing, err)
		}
		user.NewProc("DestroyIcon").Call(h)
	}
}

// Test only inside a separate, non-interactive window station. Never call
// EmptyClipboard on the interactive user's window station, even on failure.
func TestPrivateStation(t *testing.T) {
	if os.Getenv("NOCLIP_TEST_ISOLATED") != "1" {
		t.Skip("opt-in isolated Windows station test")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	prev, _, _ := user.NewProc("GetProcessWindowStation").Call()
	name := utf("NoClipPrivateTest" + strconv.Itoa(os.Getpid()))
	h, _, e := user.NewProc("CreateWindowStationW").Call(uintptr(unsafe.Pointer(name)), 0, 0x37f, 0)
	if h == 0 || prev == 0 || h == prev {
		t.Fatal("private station unavailable", e)
	}
	defer user.NewProc("CloseWindowStation").Call(h)
	set := user.NewProc("SetProcessWindowStation")
	if ok, _, e := set.Call(h); ok == 0 {
		t.Fatal("station switch failed", e)
	}
	defer set.Call(prev)
	actual, _, _ := user.NewProc("GetProcessWindowStation").Call()
	if actual != h {
		t.Fatal("unexpected station")
	}
	old, _, _ := user.NewProc("GetThreadDesktop").Call(uintptr(windowsThreadID()))
	desk, _, e := user.NewProc("CreateDesktopW").Call(uintptr(unsafe.Pointer(utf("NoClipTest"))), 0, 0, 0, 0x1ff, 0)
	if desk == 0 || old == 0 {
		t.Fatal("private desktop unavailable", e)
	}
	defer user.NewProc("CloseDesktop").Call(desk)
	switchDesk := user.NewProc("SetThreadDesktop")
	if ok, _, e := switchDesk.Call(desk); ok == 0 {
		t.Fatal("desktop switch failed", e)
	}
	defer switchDesk.Call(old)
	c := winClip{}
	dir := t.TempDir()
	files := []string{filepath.Join(dir, "파일 1.txt"), filepath.Join(dir, "empty.bin")}
	for _, p := range files {
		if err := os.WriteFile(p, []byte{}, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, v := range []value{{text: "한글\nline 2 😃"}, {paths: files}} {
		if err := c.Write(v); err != nil {
			t.Fatal("write", err)
		}
		got, err := c.Read()
		got.text = strings.ReplaceAll(got.text, "\r\n", "\n")
		if err != nil || !reflect.DeepEqual(got, v) {
			t.Fatal("read-back mismatch", err)
		}
	}
}

func windowsThreadID() uintptr {
	id, _, _ := kernel.NewProc("GetCurrentThreadId").Call()
	return id
}

func TestTrayNotice(t *testing.T) {
	n := makeNotice(1, noticeText(3))
	if unsafe.Sizeof(uintptr(0)) == 8 && (n.Size != 976 || unsafe.Offsetof(n.Title) != 820) {
		t.Fatal("NOTIFYICONDATAW layout")
	}
	if syscall.UTF16ToString(n.Title[:]) != "NoClip" || !strings.Contains(syscall.UTF16ToString(n.Info[:]), "3개") {
		t.Fatal("Windows notice")
	}
}

// Uses the real shell API against an in-memory DROPFILES block. No global clipboard.
func TestWindowsFormats(t *testing.T) {
	v := value{paths: []string{"C:\\입력 폴더\\테스트.txt", "D:\\Test\\☀.png"}}
	b, err := packWin(v)
	if err != nil {
		t.Fatal(err)
	}
	h, err := allocBlock(b)
	if err != nil {
		t.Fatal(err)
	}
	defer kernel.NewProc("GlobalFree").Call(h)
	var got value
	if err = readPaths(h, &got); err != nil || !reflect.DeepEqual(v, got) {
		t.Fatal("CF_HDROP", err)
	}
	b, err = packWin(value{text: "한글\n📄"})
	if err != nil || syscall.UTF16ToString(unsafe.Slice((*uint16)(unsafe.Pointer(&b[0])), len(b)/2)) != "한글\r\n📄" {
		t.Fatal("CF_UNICODETEXT")
	}
}
func TestListenerRegistration(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	h := makeWindow()
	if h == 0 {
		t.Fatal("cannot create message window")
	}
	defer user.NewProc("DestroyWindow").Call(h)
	ok, _, err := user.NewProc("AddClipboardFormatListener").Call(h)
	if ok == 0 {
		t.Fatal(err)
	}
	user.NewProc("RemoveClipboardFormatListener").Call(h)
}
