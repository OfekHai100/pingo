// pngtoico builds a multi-resolution Windows .ico from a single square PNG.
//
// Used to produce installer-gui/icon/setup.ico from the Pingo badge artwork;
// that .ico is then compiled into installer-gui/rsrc_windows_amd64.syso by
// github.com/akavel/rsrc, which is what actually attaches it to the exe.
// Kept here beside pgbundle/rpmextract as a build-time tool rather than
// being done by hand, so the icon can be regenerated from the source art
// reproducibly.
//
// Sizes <= 64 are written as classic 32-bit BMP/DIB entries (the format
// every Windows shell surface understands); 128 and 256 are written as
// embedded PNGs, the conventional modern encoding for the large entries and
// far smaller than the equivalent DIB.
//
// Usage: pngtoico -in badge.png -out setup.ico
package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"image"
	"image/png"
	"os"
)

var icoSizes = []int{16, 20, 24, 32, 40, 48, 64, 128, 256}

// pngAtOrAbove is the size from which entries are stored as PNG rather than
// BMP. Windows Vista and later read PNG entries; keeping the small sizes as
// DIB avoids relying on that for the ones that show up in the most places
// (taskbar, Alt-Tab, Explorer details view).
const pngAtOrAbove = 128

func main() {
	in := flag.String("in", "", "source PNG (square, with alpha)")
	out := flag.String("out", "", "destination .ico")
	flag.Parse()
	if *in == "" || *out == "" {
		fmt.Fprintln(os.Stderr, "usage: pngtoico -in badge.png -out setup.ico")
		os.Exit(2)
	}

	src, err := decodePNG(*in)
	if err != nil {
		fmt.Fprintln(os.Stderr, "pngtoico:", err)
		os.Exit(1)
	}
	b := src.Bounds()
	if b.Dx() != b.Dy() {
		fmt.Fprintf(os.Stderr, "pngtoico: source is %dx%d, expected a square image\n", b.Dx(), b.Dy())
		os.Exit(1)
	}

	type entry struct {
		size int
		data []byte
	}
	var entries []entry
	for _, s := range icoSizes {
		if s > b.Dx() {
			continue // never upscale
		}
		img := resize(src, s)
		var data []byte
		if s >= pngAtOrAbove {
			data, err = encodePNG(img)
		} else {
			data, err = encodeDIB(img)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "pngtoico:", err)
			os.Exit(1)
		}
		entries = append(entries, entry{size: s, data: data})
	}
	if len(entries) == 0 {
		fmt.Fprintln(os.Stderr, "pngtoico: no usable sizes")
		os.Exit(1)
	}

	var buf bytes.Buffer
	// ICONDIR: reserved, type(1 = icon), count
	binary.Write(&buf, binary.LittleEndian, uint16(0))
	binary.Write(&buf, binary.LittleEndian, uint16(1))
	binary.Write(&buf, binary.LittleEndian, uint16(len(entries)))

	offset := 6 + 16*len(entries)
	for _, e := range entries {
		dim := byte(e.size)
		if e.size >= 256 {
			dim = 0 // 0 means 256 in an ICONDIRENTRY
		}
		buf.WriteByte(dim)                                              // width
		buf.WriteByte(dim)                                              // height
		buf.WriteByte(0)                                                // colors in palette (0 = truecolor)
		buf.WriteByte(0)                                                // reserved
		binary.Write(&buf, binary.LittleEndian, uint16(1))              // planes
		binary.Write(&buf, binary.LittleEndian, uint16(32))             // bits per pixel
		binary.Write(&buf, binary.LittleEndian, uint32(len(e.data)))    // bytes in resource
		binary.Write(&buf, binary.LittleEndian, uint32(offset))         // offset from file start
		offset += len(e.data)
	}
	for _, e := range entries {
		buf.Write(e.data)
	}

	if err := os.WriteFile(*out, buf.Bytes(), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "pngtoico:", err)
		os.Exit(1)
	}
	fmt.Printf("pngtoico: wrote %s (%d bytes, %d sizes:", *out, buf.Len(), len(entries))
	for _, e := range entries {
		fmt.Printf(" %d", e.size)
	}
	fmt.Println(")")
}

func decodePNG(path string) (*image.NRGBA, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		return nil, err
	}
	b := img.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			out.Set(x, y, img.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return out, nil
}

// resize box-filters src down to size x size. Averaging happens in
// premultiplied space and is un-premultiplied afterwards: averaging straight
// (non-premultiplied) colors would pull the RGB of fully transparent pixels
// into the result and fringe every edge.
func resize(src *image.NRGBA, size int) *image.NRGBA {
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	for dy := 0; dy < size; dy++ {
		y0, y1 := dy*sh/size, (dy+1)*sh/size
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for dx := 0; dx < size; dx++ {
			x0, x1 := dx*sw/size, (dx+1)*sw/size
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var sr, sg, sb2, sa, n uint64
			for y := y0; y < y1; y++ {
				for x := x0; x < x1; x++ {
					r, g, b, a := src.At(x, y).RGBA() // premultiplied, 16-bit
					sr += uint64(r)
					sg += uint64(g)
					sb2 += uint64(b)
					sa += uint64(a)
					n++
				}
			}
			if n == 0 {
				n = 1
			}
			ar, ag, ab, aa := sr/n, sg/n, sb2/n, sa/n
			o := dst.PixOffset(dx, dy)
			if aa == 0 {
				dst.Pix[o+0], dst.Pix[o+1], dst.Pix[o+2], dst.Pix[o+3] = 0, 0, 0, 0
				continue
			}
			// Un-premultiply back to straight alpha for NRGBA storage.
			dst.Pix[o+0] = clamp8(ar * 0xFFFF / aa)
			dst.Pix[o+1] = clamp8(ag * 0xFFFF / aa)
			dst.Pix[o+2] = clamp8(ab * 0xFFFF / aa)
			dst.Pix[o+3] = byte(aa >> 8)
		}
	}
	return dst
}

func clamp8(v16 uint64) byte {
	v := v16 >> 8
	if v > 255 {
		return 255
	}
	return byte(v)
}

func encodePNG(img *image.NRGBA) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// encodeDIB writes a BITMAPINFOHEADER + 32bpp bottom-up BGRA pixels + a 1bpp
// AND mask, which is what an ICO's non-PNG entries contain. biHeight is
// doubled because it describes the color data and the mask together.
func encodeDIB(img *image.NRGBA) ([]byte, error) {
	w := img.Bounds().Dx()
	h := img.Bounds().Dy()

	var buf bytes.Buffer
	binary.Write(&buf, binary.LittleEndian, uint32(40))     // biSize
	binary.Write(&buf, binary.LittleEndian, int32(w))       // biWidth
	binary.Write(&buf, binary.LittleEndian, int32(h*2))     // biHeight (color + mask)
	binary.Write(&buf, binary.LittleEndian, uint16(1))      // biPlanes
	binary.Write(&buf, binary.LittleEndian, uint16(32))     // biBitCount
	binary.Write(&buf, binary.LittleEndian, uint32(0))      // biCompression = BI_RGB
	binary.Write(&buf, binary.LittleEndian, uint32(w*h*4))  // biSizeImage
	binary.Write(&buf, binary.LittleEndian, int32(0))       // biXPelsPerMeter
	binary.Write(&buf, binary.LittleEndian, int32(0))       // biYPelsPerMeter
	binary.Write(&buf, binary.LittleEndian, uint32(0))      // biClrUsed
	binary.Write(&buf, binary.LittleEndian, uint32(0))      // biClrImportant

	for y := h - 1; y >= 0; y-- { // bottom-up
		for x := 0; x < w; x++ {
			o := img.PixOffset(x, y)
			buf.WriteByte(img.Pix[o+2]) // B
			buf.WriteByte(img.Pix[o+1]) // G
			buf.WriteByte(img.Pix[o+0]) // R
			buf.WriteByte(img.Pix[o+3]) // A
		}
	}

	// AND mask: 1 = transparent. Redundant next to a real alpha channel, but
	// the format requires it and some shell surfaces still consult it.
	rowBytes := ((w + 31) / 32) * 4
	for y := h - 1; y >= 0; y-- {
		row := make([]byte, rowBytes)
		for x := 0; x < w; x++ {
			if img.Pix[img.PixOffset(x, y)+3] == 0 {
				row[x/8] |= 0x80 >> uint(x%8)
			}
		}
		buf.Write(row)
	}
	return buf.Bytes(), nil
}
