package render

import (
	"bytes"
	"image/color"
	"regexp"
	"strconv"
	"testing"

	"blitter/internal/fb"
)

// decodeSextantCells reparses a full-frame sextant present into cells.
func decodeSextantCells(t *testing.T, data string, cols, rows int) map[[2]int]sextCell {
	t.Helper()
	cells := map[[2]int]sextCell{}
	pos := regexp.MustCompile(`\x1b\[(\d+);(\d+)H`)
	fgRe := regexp.MustCompile(`\x1b\[38;2;(\d+);(\d+);(\d+)m`)
	bgRe := regexp.MustCompile(`\x1b\[48;2;(\d+);(\d+);(\d+)m`)

	var row, col int
	var fg, bg uint32
	runes := []rune(data)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r == ' ' || (r >= 0x1FB00 && r <= 0x1FB3B) || r == '█' {
			cells[[2]int{row, col}] = sextCell{fg: fg, bg: bg, ch: r}
			col++
			continue
		}
		rest := string(runes[i:])
		if loc := pos.FindStringSubmatchIndex(rest); loc != nil && loc[0] == 0 {
			row, _ = strconv.Atoi(rest[loc[2]:loc[3]])
			col, _ = strconv.Atoi(rest[loc[4]:loc[5]])
			i += loc[1] - loc[0] - 1
			continue
		}
		if loc := fgRe.FindStringSubmatchIndex(rest); loc != nil && loc[0] == 0 {
			rr, _ := strconv.Atoi(rest[loc[2]:loc[3]])
			gg, _ := strconv.Atoi(rest[loc[4]:loc[5]])
			bb, _ := strconv.Atoi(rest[loc[6]:loc[7]])
			fg = uint32(rr)<<16 | uint32(gg)<<8 | uint32(bb)
			i += loc[1] - loc[0] - 1
			continue
		}
		if loc := bgRe.FindStringSubmatchIndex(rest); loc != nil && loc[0] == 0 {
			rr, _ := strconv.Atoi(rest[loc[2]:loc[3]])
			gg, _ := strconv.Atoi(rest[loc[4]:loc[5]])
			bb, _ := strconv.Atoi(rest[loc[6]:loc[7]])
			bg = uint32(rr)<<16 | uint32(gg)<<8 | uint32(bb)
			i += loc[1] - loc[0] - 1
			continue
		}
	}
	if len(cells) != cols*rows {
		t.Fatalf("parsed %d cells, want %d", len(cells), cols*rows)
	}
	return cells
}

func TestSextantTableIntegrity(t *testing.T) {
	seen := map[[2]any]bool{}
	for mask := 1; mask < 0x3F; mask++ {
		r, swap := sextantGlyph(uint8(mask))
		if r == ' ' {
			t.Fatalf("mask %02X unresolved", mask)
		}
		key := [2]any{r, swap}
		if seen[key] {
			t.Fatalf("duplicate (glyph,swap) %U swap=%v for mask %02X", r, swap, mask)
		}
		seen[key] = true
		if r != ' ' && r != '█' && (r < 0x1FB00 || r > 0x1FB3B) {
			t.Fatalf("glyph %U outside sextant block", r)
		}
	}
	if len(seen) != 62 { // 60 sextants + █ + space
		t.Fatalf("want 62 distinct renderings, got %d", len(seen))
	}
}

func TestSextantComplementFallback(t *testing.T) {
	// pixel-order 0x2A (right column) IS in the block — no swap
	if r, swap := sextantGlyph(0x2A); swap || r != 0x1FB37 {
		t.Fatalf("0x2A should be U+1FB37 unswapped, got %q swap=%v", r, swap)
	}
	// pixel-order 0x3B and 0x3E are the two true complements
	for _, mask := range []uint8{0x3B, 0x3E} {
		r, swap := sextantGlyph(mask)
		if !swap {
			t.Fatalf("mask %02X must render swapped", mask)
		}
		m, ok := sextantMaskFromRune(r)
		if !ok {
			t.Fatalf("complement glyph %q undecodable", r)
		}
		// swapped rendering means visible pixels = complement of the glyph
		if m^0x3F != mask {
			t.Fatalf("mask %02X: glyph %U decodes %02X, want complement", mask, r, m)
		}
	}
}

func TestSextantTwoColorExact(t *testing.T) {
	s := NewSextant()
	buf := fb.NewBuffer(6, 6)
	red := color.RGBA{R: 220, A: 255}
	blue := color.RGBA{B: 220, A: 255}
	// checkerboard of 1x1 red/blue pixels — worst case, but still 2 colors
	for y := 0; y < 6; y++ {
		for x := 0; x < 6; x++ {
			if (x+y)%2 == 0 {
				buf.Set(x, y, red)
			} else {
				buf.Set(x, y, blue)
			}
		}
	}
	var out bytes.Buffer
	if err := s.Present(&out, Frame{Buf: buf, OriginCol: 1, OriginRow: 1}); err != nil {
		t.Fatal(err)
	}
	cells := decodeSextantCells(t, out.String(), 3, 2)

	for cy := 0; cy < 2; cy++ {
		for cx := 0; cx < 3; cx++ {
			c := cells[[2]int{cy + 1, cx + 1}]
			mask, ok := sextantMaskFromRune(c.ch)
			if !ok {
				t.Fatalf("cell (%d,%d) unexpected glyph %q", cx, cy, c.ch)
			}
			for r := 0; r < 3; r++ {
				for cc := 0; cc < 2; cc++ {
					want := red
					if (cx*2+cc+cy*3+r)%2 != 0 {
						want = blue
					}
					got := c.bg
					if mask&(1<<uint8(r*2+cc)) != 0 {
						got = c.fg
					}
					if got != pack(want) {
						t.Fatalf("pixel (%d,%d) in cell (%d,%d): got %06x want %06x",
							cc, r, cx, cy, got, pack(want))
					}
				}
			}
		}
	}
}

// (sextantMaskFromRune lives in sext.go)
