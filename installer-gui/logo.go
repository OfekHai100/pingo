// The Pingo wordmark in the window's header strip. Same asset the app's own
// tutorial page uses (frontend/public/pingo-wordmark.png), embedded here so
// the installer stays a single self-contained .exe with nothing to load off
// disk.
//
// Drawing a PNG on raw Win32 without a toolkit normally means GDI+; this
// avoids that entirely by decoding with the standard library's image/png,
// scaling and flattening in Go, and handing Windows a finished 32-bit DIB.
// So the only Win32 surface added is a single CreateDIBSection call.
package main

import (
	"bytes"
	_ "embed"
	"image/png"
	"unsafe"
)

//go:embed assets/pingo-wordmark.png
var wordmarkPNG []byte

// The banner's background, split out so the logo can be flattened against
// the exact same color it sits on (see loadWordmark).
const (
	bannerR = 0x1E
	bannerG = 0x3A
	bannerB = 0x5F
)

type bitmapInfoHeader struct {
	biSize          uint32
	biWidth         int32
	biHeight        int32
	biPlanes        uint16
	biBitCount      uint16
	biCompression   uint32
	biSizeImage     uint32
	biXPelsPerMeter int32
	biYPelsPerMeter int32
	biClrUsed       uint32
	biClrImportant  uint32
}

// loadWordmark decodes the embedded wordmark, scales it to targetH pixels
// tall (preserving aspect), and returns an HBITMAP plus its dimensions.
// Returns 0 on any failure -- the window is perfectly usable without the
// logo, so nothing here is worth failing startup over.
func loadWordmark(targetH int) (hbm uintptr, w, h int) {
	dst, dw, dh := renderWordmark(targetH)
	if dst == nil {
		return 0, 0, 0
	}

	bmi := bitmapInfoHeader{
		biWidth:     int32(dw),
		biHeight:    -int32(dh), // negative => top-down, matching dst's row order
		biPlanes:    1,
		biBitCount:  32,
		biSizeImage: uint32(len(dst)),
	}
	bmi.biSize = uint32(unsafe.Sizeof(bmi))

	var bits unsafe.Pointer
	ret, _, _ := procCreateDIBSection.Call(
		0,
		uintptr(unsafe.Pointer(&bmi)),
		dibRGBColors,
		uintptr(unsafe.Pointer(&bits)),
		0, 0,
	)
	if ret == 0 || bits == nil {
		return 0, 0, 0
	}
	copy(unsafe.Slice((*byte)(bits), len(dst)), dst)
	return ret, dw, dh
}

// renderWordmark does all the pixel work -- decode, flatten transparency
// against the banner color, downscale -- and returns a 32-bit top-down
// BGRX buffer ready to hand to CreateDIBSection. Split out from
// loadWordmark so it can be exercised (and its output actually looked at)
// without needing a live GDI object.
func renderWordmark(targetH int) (pix []byte, w, h int) {
	src, err := png.Decode(bytes.NewReader(wordmarkPNG))
	if err != nil {
		return nil, 0, 0
	}
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 || targetH <= 0 {
		return nil, 0, 0
	}
	dh := targetH
	dw := sw * dh / sh
	if dw <= 0 {
		return nil, 0, 0
	}

	// Flatten transparency against the banner color at full resolution
	// *before* scaling. Averaging already-opaque pixels can't produce the
	// dark fringe that averaging transparent ones does, so this sidesteps
	// halo artifacts around the letterforms without needing premultiplied
	// -> unpremultiplied round-tripping in the scaler.
	flat := make([]byte, sw*sh*3)
	for y := 0; y < sh; y++ {
		for x := 0; x < sw; x++ {
			// RGBA() is alpha-premultiplied and 16-bit per channel.
			r, g, bl, a := src.At(b.Min.X+x, b.Min.Y+y).RGBA()
			inv := 0xFFFF - a
			i := (y*sw + x) * 3
			flat[i+0] = byte((r + bannerR*inv/0xFF) >> 8)
			flat[i+1] = byte((g + bannerG*inv/0xFF) >> 8)
			flat[i+2] = byte((bl + bannerB*inv/0xFF) >> 8)
		}
	}

	// Box filter: average every source pixel falling inside each
	// destination pixel. This is a ~6x downscale, where a box average
	// looks markedly better than nearest-neighbour sampling.
	dst := make([]byte, dw*dh*4)
	for dy := 0; dy < dh; dy++ {
		y0, y1 := dy*sh/dh, (dy+1)*sh/dh
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for dx := 0; dx < dw; dx++ {
			x0, x1 := dx*sw/dw, (dx+1)*sw/dw
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var sr, sg, sb, n uint32
			for y := y0; y < y1; y++ {
				for x := x0; x < x1; x++ {
					i := (y*sw + x) * 3
					sr += uint32(flat[i+0])
					sg += uint32(flat[i+1])
					sb += uint32(flat[i+2])
					n++
				}
			}
			if n == 0 {
				n = 1
			}
			o := (dy*dw + dx) * 4
			// 32-bit BI_RGB DIBs are byte-ordered B, G, R, unused.
			dst[o+0] = byte(sb / n)
			dst[o+1] = byte(sg / n)
			dst[o+2] = byte(sr / n)
			dst[o+3] = 0
		}
	}

	return dst, dw, dh
}
