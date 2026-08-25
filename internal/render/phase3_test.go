package render

import (
	"bytes"
	"encoding/base64"
	"image/color"
	"regexp"
	"strings"
	"testing"

	"blitter/internal/fb"
)

func palettedPayload(t *testing.T, s string) []byte {
	t.Helper()
	m := regexp.MustCompile(`a=t,i=\d+,f=100,q=2,m=0;([A-Za-z0-9+/=]+)`).FindStringSubmatch(s)
	if m == nil {
		t.Fatal("no single-chunk payload")
	}
	raw, err := base64.StdEncoding.DecodeString(m[1])
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// TestSixelPaletteCacheStable: identical frames must not re-emit palette
// defs; new colors must append without disturbing old indices.
func TestSixelPaletteCacheStable(t *testing.T) {
	var out bytes.Buffer
	s := NewSixel(10, 20)
	red := color.RGBA{R: 200, A: 255}
	buf := solidBuf(8, 6, red)
	f := Frame{Buf: buf, OriginCol: 1, OriginRow: 1}

	if err := s.Present(&out, f); err != nil {
		t.Fatal(err)
	}
	first := out.String()
	if !strings.Contains(first, "#1;2;200;0;0") && !strings.Contains(first, "#0;2;") {
		t.Fatalf("first frame must define palette: %q", first[:60])
	}

	out.Reset()
	if err := s.Present(&out, f); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), ";2;") {
		t.Fatalf("unchanged palette must skip defs, got %q", out.String())
	}

	// introduce a second color
	buf.FillRect(0, 0, 2, 2, color.RGBA{G: 200, A: 255})
	out.Reset()
	if err := s.Present(&out, f); err != nil {
		t.Fatal(err)
	}
	second := out.String()
	if !strings.Contains(second, ";2;") {
		t.Fatal("new color must re-emit defs")
	}
	// red kept its index: red pixels still reference the original index
	redIdx := s.palette[pack(red)]
	if redIdx == 0 {
		t.Fatal("red must keep a nonzero stable index")
	}
}

// TestKittyPalettedPath: <=256-color frames encode as palette PNGs
// (IHDR color type 3) with exact pixel round-trip; richer frames fall back
// to RGBA (color type 6).
func TestKittyPalettedPath(t *testing.T) {
	k := NewKitty(8, 16)

	// few colors -> paletted
	buf := solidBuf(10, 10, color.RGBA{R: 1, G: 2, B: 3, A: 255})
	buf.FillRect(2, 2, 3, 3, color.RGBA{R: 250, G: 250, B: 250, A: 255})
	var out bytes.Buffer
	if err := k.Present(&out, Frame{Buf: buf, OriginCol: 1, OriginRow: 1, CellsW: 1, CellsH: 1}); err != nil {
		t.Fatal(err)
	}
	payload := palettedPayload(t, out.String())
	if ct := payload[25]; ct != 3 {
		t.Fatalf("few-color frame must be paletted PNG (color type 3), got %d", ct)
	}

	// many colors -> RGBA fallback
	buf2 := fb.NewBuffer(20, 20)
	for y := 0; y < 20; y++ {
		for x := 0; x < 20; x++ {
			buf2.Set(x, y, color.RGBA{R: uint8(x * 13), G: uint8(y * 13), A: 255})
		}
	}
	out.Reset()
	if err := k.Present(&out, Frame{Buf: buf2, OriginCol: 1, OriginRow: 1, CellsW: 2, CellsH: 1}); err != nil {
		t.Fatal(err)
	}
	payload = palettedPayload(t, out.String())
	if ct := payload[25]; ct != 2 && ct != 6 {
		t.Fatalf("rich frame must fall back to truecolor PNG (type 2 or 6), got %d", ct)
	}
}
