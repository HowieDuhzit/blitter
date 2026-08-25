package render

import (
	"bytes"
	"encoding/base64"
	"image/color"
	"image/png"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"blitter/internal/fb"
)

// TestKittyRoundTrip proves the transmitted PNG decodes back to the exact
// source pixels.
func TestKittyRoundTrip(t *testing.T) {
	var out bytes.Buffer
	k := NewKitty(8, 16)
	buf := fb.NewBuffer(24, 18)
	for y := 0; y < 18; y++ {
		for x := 0; x < 24; x++ {
			buf.Set(x, y, color.RGBA{R: uint8(x * 10), G: uint8(y * 13), B: uint8(x + y), A: 255})
		}
	}
	if err := k.Present(&out, Frame{Buf: buf, OriginCol: 1, OriginRow: 1, CellsW: 3, CellsH: 2}); err != nil {
		t.Fatal(err)
	}

	m := regexp.MustCompile(`a=t,i=1,f=100,q=2,m=0;([A-Za-z0-9+/=]+)`).
		FindStringSubmatch(out.String())
	if m == nil {
		t.Fatal("no single-chunk payload found")
	}
	raw, err := base64.StdEncoding.DecodeString(m[1])
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	for y := 0; y < 18; y++ {
		for x := 0; x < 24; x++ {
			r, g, b, a := img.At(x, y).RGBA()
			want := buf.Pix[y*24+x]
			if uint8(r>>8) != want.R || uint8(g>>8) != want.G ||
				uint8(b>>8) != want.B || uint8(a>>8) != want.A {
				t.Fatalf("pixel (%d,%d): got (%d,%d,%d,%d) want %v",
					x, y, r>>8, g>>8, b>>8, a>>8, want)
			}
		}
	}
}

type halfCell struct{ fg, bg uint32 }

// parseHalfCells reconstructs the cell grid from one full-frame half-block
// present (cursor positions + truecolor SGR + glyphs).
func parseHalfCells(t *testing.T, data string, cols, rows int) map[[2]int]halfCell {
	t.Helper()
	cells := map[[2]int]halfCell{}
	pos := regexp.MustCompile(`\x1b\[(\d+);(\d+)H`)
	fgRe := regexp.MustCompile(`\x1b\[38;2;(\d+);(\d+);(\d+)m`)
	bgRe := regexp.MustCompile(`\x1b\[48;2;(\d+);(\d+);(\d+)m`)

	var row, col int
	var fg, bg uint32
	i := 0
	for i < len(data) {
		if data[i] == 0xe2 { // start of ▀ (U+2580, 3 bytes E2 96 80)
			if i+3 > len(data) {
				break
			}
			cells[[2]int{row, col}] = halfCell{fg, bg}
			col++
			i += 3
			continue
		}
		rest := data[i:]
		if loc := pos.FindStringSubmatchIndex(rest); loc != nil && loc[0] == 0 {
			row, _ = strconv.Atoi(rest[loc[2]:loc[3]])
			col, _ = strconv.Atoi(rest[loc[4]:loc[5]])
			i += loc[1]
			continue
		}
		if loc := fgRe.FindStringSubmatchIndex(rest); loc != nil && loc[0] == 0 {
			r, _ := strconv.Atoi(rest[loc[2]:loc[3]])
			g, _ := strconv.Atoi(rest[loc[4]:loc[5]])
			b, _ := strconv.Atoi(rest[loc[6]:loc[7]])
			fg = uint32(r)<<16 | uint32(g)<<8 | uint32(b)
			i += loc[1]
			continue
		}
		if loc := bgRe.FindStringSubmatchIndex(rest); loc != nil && loc[0] == 0 {
			r, _ := strconv.Atoi(rest[loc[2]:loc[3]])
			g, _ := strconv.Atoi(rest[loc[4]:loc[5]])
			b, _ := strconv.Atoi(rest[loc[6]:loc[7]])
			bg = uint32(r)<<16 | uint32(g)<<8 | uint32(b)
			i += loc[1]
			continue
		}
		i++ // skip resets and stray bytes
	}
	if len(cells) != cols*rows {
		t.Fatalf("parsed %d cells, want %d", len(cells), cols*rows)
	}
	return cells
}

// TestHalfRoundTrip proves the half-block stream repaints the exact source
// pixels when parsed back.
func TestHalfRoundTrip(t *testing.T) {
	h := NewHalf()
	buf := fb.NewBuffer(16, 8)
	for y := 0; y < 8; y++ {
		for x := 0; x < 16; x++ {
			buf.Set(x, y, color.RGBA{
				R: uint8(x * 15), G: uint8(y * 30), B: uint8(x * y * 3 % 256), A: 255,
			})
		}
	}
	var out bytes.Buffer
	if err := h.Present(&out, Frame{Buf: buf, OriginCol: 1, OriginRow: 1}); err != nil {
		t.Fatal(err)
	}
	cells := parseHalfCells(t, out.String(), 16, 4)

	for cy := 0; cy < 4; cy++ {
		for cx := 0; cx < 16; cx++ {
			c := cells[[2]int{cy + 1, cx + 1}]
			top := buf.Pix[(2*cy)*16+cx]
			bot := buf.Pix[(2*cy+1)*16+cx]
			wantTop := uint32(top.R)<<16 | uint32(top.G)<<8 | uint32(top.B)
			wantBot := uint32(bot.R)<<16 | uint32(bot.G)<<8 | uint32(bot.B)
			if c.fg != wantTop || c.bg != wantBot {
				t.Fatalf("cell (%d,%d): got fg=%06x bg=%06x, want %06x/%06x",
					cx, cy, c.fg, c.bg, wantTop, wantBot)
			}
		}
	}
}

// TestSixelRoundTrip decodes palette + bands back to RGB and compares to the
// source within quantization tolerance.
func TestSixelRoundTrip(t *testing.T) {
	s := NewSixel(10, 20)
	buf := fb.NewBuffer(12, 12)
	for y := 0; y < 12; y++ {
		for x := 0; x < 12; x++ {
			buf.Set(x, y, color.RGBA{R: uint8(x * 20), G: uint8(y * 20), B: 90, A: 255})
		}
	}
	var out bytes.Buffer
	if err := s.Present(&out, Frame{Buf: buf, OriginCol: 1, OriginRow: 1}); err != nil {
		t.Fatal(err)
	}
	got := out.String()

	// Palette: #i;2;r;g;b with 0-100 components.
	pal := map[uint8][3]int{}
	for _, m := range regexp.MustCompile(`#(\d+);2;(\d+);(\d+);(\d+)`).
		FindAllStringSubmatch(got, -1) {
		idx, _ := strconv.Atoi(m[1])
		r, _ := strconv.Atoi(m[2])
		g, _ := strconv.Atoi(m[3])
		b, _ := strconv.Atoi(m[4])
		pal[uint8(idx)] = [3]int{r * 255 / 100, g * 255 / 100, b * 255 / 100}
	}
	if len(pal) == 0 {
		t.Fatal("no palette parsed")
	}

	// Data section: everything after the final palette definition.
	lastDef := regexp.MustCompile(`#\d+;\d+;\d+;\d+;\d+`).FindAllStringIndex(got, -1)
	body := got[lastDef[len(lastDef)-1][1]:]
	body = body[:strings.Index(body, "\x1b\\")]

	bands := strings.Split(body, "-")
	if len(bands) != 2 {
		t.Fatalf("want 2 bands for 12 rows, got %d", len(bands))
	}
	pix := make([][]uint8, 12)
	for i := range pix {
		pix[i] = make([]uint8, 12)
	}
	cur := uint8(0)
	tokens := regexp.MustCompile(`#(\d+)|!(\d+)(.)|(\$)|(.)`).FindAllStringSubmatch
	for bi, band := range bands {
		sixelColX = 0 // each band restarts at column 0
		for _, tok := range tokens(band, -1) {
			switch {
			case tok[1] != "":
				v, _ := strconv.Atoi(tok[1])
				cur = uint8(v)
			case tok[2] != "":
				n, _ := strconv.Atoi(tok[2])
				v := tok[3][0] - '?'
				for k := 0; k < n; k++ {
					fillSixelCol(pix, bi, cur, v)
				}
			case tok[4] == "$":
				sixelColX = 0 // CRS: back to column 0
			case tok[5] != "":
				fillSixelCol(pix, bi, cur, tok[5][0]-'?')
			}
		}
	}

	for y := 0; y < 12; y++ {
		for x := 0; x < 12; x++ {
			want := buf.Pix[y*12+x]
			c := pal[pix[y][x]]
			if abs(c[0]-int(want.R)) > 4 || abs(c[1]-int(want.G)) > 4 || abs(c[2]-int(want.B)) > 4 {
				t.Fatalf("pixel (%d,%d): decoded %v want %v", x, y, c, want)
			}
		}
	}
}

func fillSixelCol(pix [][]uint8, band int, colorIdx, mask uint8) {
	x := sixelColX
	for r := 0; r < 6; r++ {
		if mask&(1<<r) != 0 {
			y := band*6 + r
			if y < len(pix) && x < len(pix[y]) {
				pix[y][x] = colorIdx
			}
		}
	}
	sixelColX++
}

var sixelColX int

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
