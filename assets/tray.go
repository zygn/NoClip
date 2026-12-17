package assets

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"sync"
)

// Only the tray changes with the connection. Keep the launcher and the
// executable's icon in their original colors.
func TrayIconFor(sharing bool) []byte {
	if sharing {
		return TrayIcon
	}
	return inactiveIcon()
}

var inactiveIcon = sync.OnceValue(func() []byte {
	icon, err := grayscale(TrayIcon)
	if err != nil {
		return TrayIcon
	}
	return icon
})

// NoClip.ico contains one PNG per Windows display size. Preserve each size
// and update its directory entry as the compressed lengths change.
func grayscale(src []byte) ([]byte, error) {
	le := binary.LittleEndian
	if len(src) < 6 || le.Uint32(src) != 0x00010000 {
		return grayPNG(src)
	}
	end := 6 + 16*int(le.Uint16(src[4:]))
	if end == 6 || end > len(src) {
		return nil, image.ErrFormat
	}
	out := bytes.Clone(src[:end])
	for i := 6; i < end; i += 16 {
		start := uint64(le.Uint32(src[i+12:]))
		stop := start + uint64(le.Uint32(src[i+8:]))
		if start < uint64(end) || stop > uint64(len(src)) {
			return nil, image.ErrFormat
		}
		frame, err := grayPNG(src[start:stop])
		if err != nil {
			return nil, err
		}
		le.PutUint32(out[i+8:], uint32(len(frame)))
		le.PutUint32(out[i+12:], uint32(len(out)))
		out = append(out, frame...)
	}
	return out, nil
}

func grayPNG(src []byte) ([]byte, error) {
	img, err := png.Decode(bytes.NewReader(src))
	if err != nil {
		return nil, err
	}
	dst := image.NewNRGBA(img.Bounds())
	for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
		for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			gray := uint8((299*uint32(c.R) + 587*uint32(c.G) + 114*uint32(c.B) + 500) / 1000)
			dst.SetNRGBA(x, y, color.NRGBA{R: gray, G: gray, B: gray, A: c.A})
		}
	}
	var out bytes.Buffer
	err = png.Encode(&out, dst)
	return out.Bytes(), err
}
