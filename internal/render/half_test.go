package render

import (
	"bytes"
	"image/color"
	"strings"
	"testing"

	"blitter/internal/fb"
)

func solidBuf(w, h int, c color.RGBA) *fb.Buffer {
	b := fb.NewBuffer(w, h)
	b.Clear(c)
	return b
}

func TestHalfFirstFramePaintsEverything(t *testing.T) {
	var out bytes.Buffer
	h := NewHalf()
	buf := solidBuf(4, 4, color.RGBA{R: 255, G: 0, B: 0, A: 255})
	if err := h.Present(&out, Frame{Buf: buf, OriginCol: 1, OriginRow: 1}); err != nil {
		t.Fatal(err)
	}
	s := out.String()
	if got := strings.Count(s, "▀"); got != 8 { // 4x4 px -> 4x2 cells
		t.Fatalf("want 8 cells painted, got %d in %q", got, s)
	}
	if !strings.Contains(s, "\x1b[38;2;255;0;0m") || !strings.Contains(s, "\x1b[48;2;255;0;0m") {
		t.Fatal("must set truecolor fg and bg")
	}
}

func TestHalfSkipsUnchangedCells(t *testing.T) {
	var out bytes.Buffer
	h := NewHalf()
	c := color.RGBA{R: 10, G: 20, B: 30, A: 255}
	buf := solidBuf(6, 6, c)
	f := Frame{Buf: buf, OriginCol: 1, OriginRow: 1}
	if err := h.Present(&out, f); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := h.Present(&out, f); err != nil {
		t.Fatal(err)
	}
	if out.Len() != 0 {
		t.Fatalf("identical frame must emit nothing, got %q", out.String())
	}

	buf.Set(2, 3, color.RGBA{G: 255, A: 255}) // one subcell change
	out.Reset()
	if err := h.Present(&out, f); err != nil {
		t.Fatal(err)
	}
	s := out.String()
	if strings.Count(s, "▀") != 1 {
		t.Fatalf("one changed pixel = one cell repaint, got %q", s)
	}
	if !strings.Contains(s, "\x1b[2;3H") { // px(2,3): cell col 2, cell row 1 -> term row 1+1, col 1+2
		t.Fatalf("changed cell must be addressed: %q", s)
	}
}

func TestHalfInvalidateRepaints(t *testing.T) {
	var out bytes.Buffer
	h := NewHalf()
	buf := solidBuf(4, 4, color.RGBA{A: 255})
	f := Frame{Buf: buf, OriginCol: 1, OriginRow: 1}
	_ = h.Present(&out, f)
	out.Reset()
	h.Invalidate()
	_ = h.Present(&out, f)
	if strings.Count(out.String(), "▀") != 8 {
		t.Fatalf("invalidate must force full repaint, got %q", out.String())
	}
}

func TestHalfCellsFor(t *testing.T) {
	w, n := NewHalf().CellsFor(80, 45)
	if w != 80 || n != 23 {
		t.Fatalf("got %dx%d want 80x23", w, n)
	}
}

func TestHalfPaintsOddTrailingRow(t *testing.T) {
	var out bytes.Buffer
	h := NewHalf()
	buf := solidBuf(2, 3, color.RGBA{R: 10, G: 20, B: 30, A: 255})
	buf.Set(1, 2, color.RGBA{R: 200, G: 100, B: 50, A: 255})
	if err := h.Present(&out, Frame{Buf: buf, OriginCol: 1, OriginRow: 1}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(out.String(), "▀"); got != 4 {
		t.Fatalf("2x3 pixels require 2x2 cells, painted %d: %q", got, out.String())
	}
	if !strings.Contains(out.String(), "\x1b[2;1H") {
		t.Fatalf("trailing pixel row was not addressed: %q", out.String())
	}
}
