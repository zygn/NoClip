package assets

import (
	"bytes"
	"encoding/binary"
	"image/png"
	"os"
	"testing"
)

func TestTrayIcon(t *testing.T) {
	if !bytes.Equal(TrayIconFor(true), TrayIcon) || bytes.Equal(TrayIconFor(false), TrayIcon) {
		t.Fatal("wrong active or inactive icon")
	}
	compare := func(before, after []byte) {
		t.Helper()
		orig, err := png.Decode(bytes.NewReader(before))
		if err != nil {
			t.Fatal(err)
		}
		gray, err := png.Decode(bytes.NewReader(after))
		if err != nil {
			t.Fatal(err)
		}
		if orig.Bounds() != gray.Bounds() {
			t.Fatal("resized icon")
		}
		for y := 0; y < orig.Bounds().Dy(); y++ {
			for x := 0; x < orig.Bounds().Dx(); x++ {
				_, _, _, wantAlpha := orig.At(x, y).RGBA()
				r, g, b, a := gray.At(x, y).RGBA()
				if r != g || g != b || a != wantAlpha {
					t.Fatal("unexpected color or transparency", x, y)
				}
			}
		}
	}
	for _, name := range []string{"NoClip.png", "NoClip.ico"} {
		before, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		after, err := grayscale(before)
		if err != nil {
			t.Fatal(err)
		}
		if name == "NoClip.png" {
			compare(before, after)
			continue
		}
		le := binary.LittleEndian
		n := int(le.Uint16(before[4:]))
		if n == 0 || !bytes.Equal(before[:6], after[:6]) {
			t.Fatal("icon directory changed")
		}
		for i := 6; i < 6+16*n; i += 16 {
			frame := func(buf []byte) []byte {
				off := le.Uint32(buf[i+12:])
				return buf[off : off+le.Uint32(buf[i+8:])]
			}
			compare(frame(before), frame(after))
		}
	}
}
