package render

import (
	"bytes"
	"encoding/base64"
	"image/color"
	"regexp"
	"strings"
	"testing"
)

func TestKittyPresentSequenceShape(t *testing.T) {
	var out bytes.Buffer
	k := NewKitty(8, 16)
	buf := solidBuf(8, 16, color.RGBA{R: 1, G: 2, B: 3, A: 255})

	if err := k.Present(&out, Frame{Buf: buf, OriginCol: 3, OriginRow: 2, CellsW: 1, CellsH: 1}); err != nil {
		t.Fatal(err)
	}
	s := out.String()
	if !strings.Contains(s, "\x1b_Ga=t,i=1,f=100,q=2,m=0;") || !strings.Contains(s, "iVBORw0KGgo") {
		t.Fatal("first frame must transmit PNG payload")
	}
	if !strings.Contains(s, "\x1b[2;3H") {
		t.Fatal("must position cursor at origin before placing")
	}
	if !strings.Contains(s, "\x1b_Ga=p,i=1,p=1,c=1,r=1,q=2\x1b\\") {
		t.Fatal("must place image sized to cell footprint")
	}
	if strings.Contains(s, "a=d,d=i") {
		t.Fatal("no delete expected on first frame")
	}

	out.Reset()
	if err := k.Present(&out, Frame{Buf: buf, OriginCol: 3, OriginRow: 2, CellsW: 1, CellsH: 1}); err != nil {
		t.Fatal(err)
	}
	s = out.String()
	if !strings.Contains(s, "i=2") || !strings.Contains(s, "\x1b_Ga=d,d=i,i=1,q=2\x1b\\") {
		t.Fatalf("second frame must place id=2 and retire id=1: %q", s)
	}

	if err := k.Close(&out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "\x1b_Ga=d,d=a,q=2\x1b\\") {
		t.Fatal("close must wipe all images")
	}
	if strings.Count(s, "\x1b_G") != strings.Count(s, "\x1b\\") {
		t.Fatal("all APCs must be ST-terminated")
	}
}

func TestKittyPayloadIsPNGOfBuffer(t *testing.T) {
	var out bytes.Buffer
	k := NewKitty(10, 20)
	c := color.RGBA{R: 250, G: 100, B: 50, A: 255}
	buf := solidBuf(2, 2, c)
	if err := k.Present(&out, Frame{Buf: buf, OriginCol: 1, OriginRow: 1, CellsW: 1, CellsH: 1}); err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`m=0;([A-Za-z0-9+/=]+)`).FindStringSubmatch(out.String())
	if m == nil {
		t.Fatal("no base64 payload found")
	}
	raw, err := base64.StdEncoding.DecodeString(m[1])
	if err != nil {
		t.Fatalf("payload not valid base64: %v", err)
	}
	if len(raw) < 8 || raw[0] != 0x89 || raw[1] != 'P' || raw[2] != 'N' || raw[3] != 'G' {
		t.Fatal("payload is not a PNG")
	}
}

func TestKittyCellsForRoundsUp(t *testing.T) {
	k := NewKitty(8, 16)
	w, n := k.CellsFor(100, 100)
	if w != 13 || n != 7 {
		t.Fatalf("got %dx%d, want 13x7", w, n)
	}
}

func TestKittyPalettedPathAcceptsExactly256Colors(t *testing.T) {
	k := NewKitty(10, 20)
	buf := solidBuf(256, 1, color.RGBA{A: 255})
	for i := range buf.Pix {
		buf.Pix[i] = color.RGBA{R: uint8(i), G: uint8(i >> 8), A: 255}
	}
	img, ok := k.palettedImage(buf)
	if !ok {
		t.Fatal("exactly 256 colors must use the paletted PNG path")
	}
	if got := len(img.Palette); got != 256 {
		t.Fatalf("palette has %d colors, want 256", got)
	}
}

func TestKittyPalettedPathRejects257Colors(t *testing.T) {
	k := NewKitty(10, 20)
	buf := solidBuf(257, 1, color.RGBA{A: 255})
	for i := range buf.Pix {
		buf.Pix[i] = color.RGBA{R: uint8(i), G: uint8(i >> 8), A: 255}
	}
	if _, ok := k.palettedImage(buf); ok {
		t.Fatal("257 colors must fall back to RGBA")
	}
}
