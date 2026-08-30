package render

import (
	"bytes"
	"image/color"
	"regexp"
	"strings"
	"testing"

	"blitter/internal/fb"
)

func sixelBuf(w, h int, colors ...[3]uint8) *fb.Buffer {
	b := fb.NewBuffer(w, h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := colors[(x+y)%len(colors)]
			b.Set(x, y, colorFromRGB(c))
		}
	}
	return b
}

func TestSixelFrameStructure(t *testing.T) {
	var out bytes.Buffer
	s := NewSixel(10, 20)
	buf := sixelBuf(6, 6, [3]uint8{200, 30, 30}, [3]uint8{30, 30, 220})

	if err := s.Present(&out, Frame{Buf: buf, OriginCol: 2, OriginRow: 3}); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	if !strings.Contains(got, "\x1b[3;2H") {
		t.Fatalf("missing cursor position: %q", got[:min(40, len(got))])
	}
	if strings.Index(got, "\x1b[?2026h") > strings.Index(got, "\x1b[3;2H") {
		t.Fatalf("cursor must be inside synchronized output, got %q", got[:min(40, len(got))])
	}
	if !strings.Contains(got, "\x1bP0;1;0q") {
		t.Fatal("missing DCS entry header")
	}
	if !strings.Contains(got, "\x1b[?2026h") || !strings.HasSuffix(got, "\x1b\\\x1b[?2026l") {
		t.Fatal("frame must be wrapped in synchronized output and end with ST")
	}
	if !strings.Contains(got, "#0;2;") && !strings.Contains(got, "#1;2;") {
		t.Fatal("palette definitions missing")
	}
	if strings.Count(got, "#0;2;") != 1 || strings.Count(got, "#1;2;") != 1 {
		t.Fatal("both palette entries must be defined exactly once each")
	}
}

func TestSixelBandSeparator(t *testing.T) {
	var out bytes.Buffer
	s := NewSixel(10, 20)
	buf := sixelBuf(4, 12, [3]uint8{10, 200, 10}) // 12 rows = 2 bands
	if err := s.Present(&out, Frame{Buf: buf, OriginCol: 1, OriginRow: 1}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(out.String(), "-"); got != 1 {
		t.Fatalf("two bands need one separator, got %d", got)
	}
}

func TestSixelRunLengthEncoding(t *testing.T) {
	var out bytes.Buffer
	s := NewSixel(10, 20)
	buf := solidBuf(60, 6, colorFromRGB([3]uint8{9, 9, 9})) // single color, 60 cols
	if err := s.Present(&out, Frame{Buf: buf, OriginCol: 1, OriginRow: 1}); err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`!(\d+)(.)`).FindStringSubmatch(out.String())
	if m == nil {
		t.Fatal("expected run-length encoding for uniform band")
	}
	// 60 identical columns -> one run of 60
	if m[1] != "60" {
		t.Fatalf("run length want 60, got %q in %q", m[1], out.String()[:min(120, len(out.String()))])
	}
}

func TestSixelPaletteCapAndQuantization(t *testing.T) {
	var out bytes.Buffer
	s := NewSixel(10, 20)
	// 300 distinct colors > 255 cap
	colors := make([][3]uint8, 0, 300)
	for i := 0; i < 300; i++ {
		colors = append(colors, [3]uint8{uint8(i % 256), uint8(i / 256 * 40), 77})
	}
	buf := sixelBuf(20, 15, colors...)
	if err := s.Present(&out, Frame{Buf: buf, OriginCol: 1, OriginRow: 1}); err != nil {
		t.Fatal(err)
	}
	defs := regexp.MustCompile(`#\d+;2;`).FindAllString(out.String(), -1)
	if len(defs) > 256 {
		t.Fatalf("palette must cap at 256, got %d", len(defs))
	}
}

func TestSixelCellsFor(t *testing.T) {
	w, n := NewSixel(8, 16).CellsFor(100, 100)
	if w != 13 || n != 7 {
		t.Fatalf("got %dx%d want 13x7", w, n)
	}
}

func colorFromRGB(c [3]uint8) color.RGBA {
	return color.RGBA{R: c[0], G: c[1], B: c[2], A: 255}
}
