package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"runtime"
	"strconv"
	"syscall"
	"unsafe"

	"github.com/ncruces/zenity"
	"golang.org/x/sys/windows"
)

const (
	idSave        = 1
	idCancel      = 2
	idReset       = 100
	idCount       = 101
	idMiB         = 102
	idCountSlider = 103
	idSizeSlider  = 104
	idHint        = 105
	formDone      = 0x8000 + 42
)

var (
	limitProc = windows.NewCallback(limitWindowProc)
	sendWin   = user.NewProc("SendMessageW")
	getItem   = user.NewProc("GetDlgItem")
	postWin   = user.NewProc("PostMessageW")
)

// Standard DLGTEMPLATE, in dialog units. Windows scales the controls with
// the dialog font. Each DLGITEMTEMPLATE starts on a four-byte boundary.
type templateBytes []byte

func (b *templateBytes) word(v ...uint16) {
	for _, x := range v {
		*b = binary.LittleEndian.AppendUint16(*b, x)
	}
}
func (b *templateBytes) dword(v uint32) { *b = binary.LittleEndian.AppendUint32(*b, v) }
func (b *templateBytes) text(s string)  { b.word(syscall.StringToUTF16(s)...) }
func limitTemplate(prev limits) []byte {
	const (
		base  = 0x50000000 // WS_CHILD | WS_VISIBLE
		tab   = 0x10000
		edit  = tab | 0x0080 | 0x0002 // ES_AUTOHSCROLL | ES_RIGHT
		track = tab | 0x0010          // TBS_NOTICKS
	)
	var b templateBytes
	b.dword(0x80c808c0) // popup, caption, system menu, centered, DS_SETFONT
	b.dword(0)
	b.word(0, 0, 0, 278, 170, 0, 0)
	b.text("NoClip 파일 수신 한도")
	b.word(10)
	b.text("Segoe UI")
	var count uint16
	add := func(class, caption string, id, x, y, width, height uint16, style uint32) {
		if len(b)%4 != 0 {
			b.word(0)
		}
		b.dword(base | style)
		if class == "EDIT" {
			b.dword(0x200)
		} else {
			b.dword(0)
		}
		b.word(x, y, width, height, id)
		b.text(class)
		b.text(caption)
		b.word(0)
		count++
	}
	label := func(s string, x, y, w uint16) { add("STATIC", s, 0xffff, x, y, w, 11, 0) }
	label("한 번에 주고받는 파일에 적용됩니다. 두 PC의 설정이 함께 바뀝니다.", 12, 10, 254)
	row := func(title, unit string, y, barID, fieldID uint16, n int) {
		label(title, 12, y, 164)
		add("msctls_trackbar32", "", barID, 10, y+12, 170, 20, track)
		add("EDIT", strconv.Itoa(n), fieldID, 187, y+11, 55, 17, edit)
		label(unit, 247, y+14, 25)
	}
	row("최대 파일 수", "개", 31, idCountSlider, idCount, prev.Count)
	row("최대 총용량", "MiB", 72, idSizeSlider, idMiB, prev.MiB)
	add("STATIC", "", idHint, 12, 110, 255, 14, 0)
	add("STATIC", "", 0xffff, 12, 130, 254, 1, 0x10) // SS_ETCHEDHORZ
	add("BUTTON", "기본값 복원", idReset, 12, 140, 70, 19, tab)
	add("BUTTON", "취소", idCancel, 147, 140, 56, 19, tab)
	add("BUTTON", "저장", idSave, 209, 140, 57, 19, tab|1)
	binary.LittleEndian.PutUint16(b[8:], count)
	return b
}

func item(h, id uintptr) uintptr { control, _, _ := getItem.Call(h, id); return control }
func setField(h, id uintptr, s string) {
	user.NewProc("SetDlgItemTextW").Call(h, id, uintptr(unsafe.Pointer(utf(s))))
}
func readField(h, id uintptr) string {
	var b [32]uint16
	user.NewProc("GetDlgItemTextW").Call(h, id, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
	return syscall.UTF16ToString(b[:])
}
func formValues(h uintptr) limits { return parseLimits(readField(h, idCount), readField(h, idMiB)) }
func updateFields(h uintptr) {
	n := formValues(h)
	hint := "1 GiB는 1,024 MiB입니다."
	if n.Count == 0 {
		hint = "파일 수는 1부터 1,024 사이의 정수로 입력하세요."
	} else if n.MiB == 0 {
		hint = "총용량은 1부터 1,048,576 MiB 사이의 정수로 입력하세요."
	} else if n.MiB >= 1024 {
		hint = fmt.Sprintf("총용량은 약 %.2f GiB입니다.", float64(n.MiB)/1024)
	}
	setField(h, idHint, hint)
	var enable uintptr
	if n.valid() {
		enable = 1
	}
	user.NewProc("EnableWindow").Call(item(h, idSave), enable)
	// TBM_SETPOS does not send WM_HSCROLL, so this cannot overwrite typed input.
	if n.Count > 0 {
		sendWin.Call(item(h, idCountSlider), 0x405, 1, uintptr(stepIndex(countSteps, n.Count)))
	}
	if n.MiB > 0 {
		sendWin.Call(item(h, idSizeSlider), 0x405, 1, uintptr(stepIndex(sizeSteps, n.MiB)))
	}
}
func limitWindowProc(h, msg, w, l uintptr) uintptr {
	switch msg {
	case 0x110: // WM_INITDIALOG
		sendWin.Call(h, 0x80, 0, appIcon(true)) // WM_SETICON
		sendWin.Call(h, 0x80, 1, appIcon(false))
		for id, steps := range map[uintptr][]int{idCountSlider: countSteps, idSizeSlider: sizeSteps} {
			bar := item(h, id)
			sendWin.Call(bar, 0x406, 1, uintptr(len(steps)-1)<<16) // TBM_SETRANGE
			sendWin.Call(bar, 0x415, 0, 8)                         // TBM_SETPAGESIZE
		}
		for _, id := range []uintptr{idCount, idMiB} {
			sendWin.Call(item(h, id), 0xc5, 10, 0)
		} // EM_SETLIMITTEXT
		updateFields(h)
		return 1
	case 0x114: // WM_HSCROLL
		field, steps := uintptr(idCount), countSteps
		if l == item(h, idSizeSlider) {
			field, steps = idMiB, sizeSteps
		} else if l != item(h, idCountSlider) {
			return 0
		}
		pos, _, _ := sendWin.Call(l, 0x400, 0, 0)
		if pos < uintptr(len(steps)) {
			setField(h, field, strconv.Itoa(steps[pos]))
		}
		return 1
	case 0x111: // WM_COMMAND
		switch id := w & 0xffff; id {
		case idCount, idMiB:
			if w>>16 == 0x300 && item(h, idSave) != 0 {
				updateFields(h)
			}
		case idReset:
			d := defaults()
			setField(h, idCount, strconv.Itoa(d.Count))
			setField(h, idMiB, strconv.Itoa(d.MiB))
		case idSave:
			if formValues(h).valid() {
				postWin.Call(h, formDone, idSave, 0)
			}
		case idCancel:
			postWin.Call(h, formDone, idCancel, 0)
		default:
			return 0
		}
		return 1
	case 0x10: // WM_CLOSE
		postWin.Call(h, formDone, idCancel, 0)
		return 1
	}
	return 0
}

func newLimitWindow(prev limits) (uintptr, error) {
	init := windows.NewLazySystemDLL("comctl32.dll").NewProc("InitCommonControlsEx")
	flags := [2]uint32{8, 4} // ICC_BAR_CLASSES
	if ok, _, err := init.Call(uintptr(unsafe.Pointer(&flags))); ok == 0 {
		return 0, err
	}
	data := limitTemplate(prev)
	instance, _, _ := kernel.NewProc("GetModuleHandleW").Call(0)
	h, _, err := user.NewProc("CreateDialogIndirectParamW").Call(instance, uintptr(unsafe.Pointer(&data[0])), 0, limitProc, 0)
	if h == 0 {
		return 0, err
	}
	if item(h, idCountSlider) == 0 || item(h, idSizeSlider) == 0 {
		user.NewProc("DestroyWindow").Call(h)
		return 0, errors.New("trackbar unavailable")
	}
	return h, nil
}
func editLimits(ctx context.Context, prev limits) (limits, bool) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	h, err := newLimitWindow(prev)
	if err != nil {
		zenity.Error("수신 한도 창을 열 수 없습니다.", zenity.Title("NoClip"))
		return prev, false
	}
	defer user.NewProc("DestroyWindow").Call(h)
	stop := context.AfterFunc(ctx, func() { postWin.Call(h, formDone, idCancel, 0) })
	defer stop()
	user.NewProc("ShowWindow").Call(h, 5)
	user.NewProc("SetForegroundWindow").Call(h)
	var m struct {
		hwnd uintptr
		msg  uint32
		w, l uintptr
		t    uint32
		x, y int32
		priv uint32
	}
	get := user.NewProc("GetMessageW")
	isDialog := user.NewProc("IsDialogMessageW")
	translate := user.NewProc("TranslateMessage")
	dispatch := user.NewProc("DispatchMessageW")
	for ctx.Err() == nil {
		ok, _, _ := get.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ok) <= 0 {
			break
		}
		if m.hwnd == h && m.msg == formDone {
			if m.w != idSave || ctx.Err() != nil {
				break
			}
			if v := formValues(h); v.valid() {
				return v, true
			}
			continue
		}
		if handled, _, _ := isDialog.Call(h, uintptr(unsafe.Pointer(&m))); handled == 0 {
			translate.Call(uintptr(unsafe.Pointer(&m)))
			dispatch.Call(uintptr(unsafe.Pointer(&m)))
		}
	}
	return prev, false
}
