package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"testing"
)

// TestRenderWordmark checks the scaled wordmark comes out with sane
// dimensions and is actually composited against the banner color rather
// than left transparent-black.
func TestRenderWordmark(t *testing.T) {
	pix, w, h := renderWordmark(logoHeight)
	if pix == nil {
		t.Fatal("renderWordmark returned nil")
	}
	if h != logoHeight {
		t.Errorf("height = %d, want %d", h, logoHeight)
	}
	// Width must follow the source's aspect ratio -- derived from the
	// embedded asset rather than hardcoded, so changing logoHeight (or the
	// artwork) doesn't turn this into a false failure.
	src, err := png.Decode(bytes.NewReader(wordmarkPNG))
	if err != nil {
		t.Fatal(err)
	}
	sb := src.Bounds()
	if want := sb.Dx() * logoHeight / sb.Dy(); w != want {
		t.Errorf("width = %d, want %d for a %dx%d source scaled to %dpx tall", w, want, sb.Dx(), sb.Dy(), logoHeight)
	}
	if len(pix) != w*h*4 {
		t.Fatalf("buffer len = %d, want %d", len(pix), w*h*4)
	}
	// The top-left pixel is transparent in the source, so it must have been
	// flattened to exactly the banner color (stored B,G,R).
	if pix[0] != bannerB || pix[1] != bannerG || pix[2] != bannerR {
		t.Errorf("corner pixel = B%d G%d R%d, want the banner color B%d G%d R%d",
			pix[0], pix[1], pix[2], bannerB, bannerG, bannerR)
	}
}

// TestWriteBannerPreview is not an assertion -- it renders the banner strip
// exactly as the window will draw it (wordmark composited over the banner
// color, same sizes and centering) to PINGO_BANNER_PREVIEW, so the result
// can be looked at. Skipped unless that env var is set.
func TestWriteBannerPreview(t *testing.T) {
	out := os.Getenv("PINGO_BANNER_PREVIEW")
	if out == "" {
		t.Skip("set PINGO_BANNER_PREVIEW=<path.png> to render a preview")
	}
	pix, lw, lh := renderWordmark(logoHeight)
	if pix == nil {
		t.Fatal("renderWordmark returned nil")
	}

	const clientW = 644
	img := image.NewRGBA(image.Rect(0, 0, clientW, bannerHeight))
	for y := 0; y < bannerHeight; y++ {
		for x := 0; x < clientW; x++ {
			img.Set(x, y, color.RGBA{R: bannerR, G: bannerG, B: bannerB, A: 255})
		}
	}
	ox := (clientW - lw) / 2
	oy := (bannerHeight-lh)/2 - 8
	for y := 0; y < lh; y++ {
		for x := 0; x < lw; x++ {
			i := (y*lw + x) * 4
			img.Set(ox+x, oy+y, color.RGBA{R: pix[i+2], G: pix[i+1], B: pix[i+0], A: 255})
		}
	}

	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	t.Logf("wrote %s (%dx%d, logo %dx%d at %d,%d)", out, clientW, bannerHeight, lw, lh, ox, oy)
}
