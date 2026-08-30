package render

import (
	"bytes"
	"fmt"
	"io"

	"blitter/internal/fb"
)

// Sextants are Unicode 13 "symbols for legacy computing" (U+1FB00..U+1FB3B):
// each glyph fills 2 of 6 sub-pixels per cell (2 columns x 3 rows), giving
// 3x the resolution of half-blocks. A cell has only fg+bg, so blocks with
// more than two distinct colors get the best two-color approximation.

// The sextant block lists 60 glyphs covering six-bit masks 0x01..0x3C in
// "sextant bit" order, where bit n-1 = sextant number n (1=upper-left,
// 2=middle-left, 3=lower-left, 4=upper-right, 5=middle-right, 6=lower-right).
// Masks 0x00 (empty), 0x3F (full), and the two complements 0x3D/0x3E are
// absent from the block and render via fallbacks with fg/bg swapped.

// pixelToSextant converts a pixel-order bit (row*2+col) to sextant-order bit.
var pixelToSextant = [6]uint8{0, 3, 1, 4, 2, 5}

// sextantGlyph returns the glyph for a pixel-order mask and whether fg/bg
// must be swapped (complement rendering).
func sextantGlyph(mask uint8) (rune, bool) {
	switch mask {
	case 0:
		return ' ', false
	case 0x3F:
		return '█', false
	}
	sm := uint8(0)
	for pb := uint8(0); pb < 6; pb++ {
		if mask&(1<<pb) != 0 {
			sm |= 1 << pixelToSextant[pb]
		}
	}
	if sm >= 0x01 && sm <= 0x3C {
		return rune(0x1FB00 + int(sm) - 1), false
	}
	if csm := sm ^ 0x3F; csm >= 0x01 && csm <= 0x3C {
		return rune(0x1FB00 + int(csm) - 1), true
	}
	return ' ', false
}

// sextantMaskFromRune inverts the mapping (for tests/decoders).
func sextantMaskFromRune(r rune) (uint8, bool) {
	if r < 0x1FB00 || r > 0x1FB3B {
		switch r {
		case '█':
			return 0x3F, true
		case ' ':
			return 0, true
		}
		return 0, false
	}
	sm := uint8(r - 0x1FB00 + 1)
	var mask uint8
	for sb := uint8(0); sb < 6; sb++ {
		if sm&(1<<sb) != 0 {
			for pb, conv := range pixelToSextant {
				if conv == sb {
					mask |= 1 << pb
				}
			}
		}
	}
	return mask, true
}

type sextCell struct {
	fg, bg uint32
	ch     rune
}

// Sextant presents the framebuffer at 2x3 sub-pixels per truecolor cell.
type Sextant struct {
	prev     []sextCell
	havePrev bool
	lastFG   uint32
	lastBG   uint32
	fgSet    bool

	// scratch for per-cell approximation
	colors [6]uint32
	counts [6]int
}

func NewSextant() *Sextant {
	return &Sextant{lastFG: ^uint32(0), lastBG: ^uint32(0)}
}

func (s *Sextant) Name() string { return "sextant" }

func (s *Sextant) Init(w io.Writer) error { return nil }

func (s *Sextant) Invalidate() {
	s.havePrev = false
	s.lastFG = ^uint32(0)
	s.lastBG = ^uint32(0)
	s.fgSet = false
}

func (s *Sextant) CellsFor(bufW, bufH int) (int, int) {
	return (bufW + 1) / 2, (bufH + 2) / 3
}

func (s *Sextant) Present(w io.Writer, f Frame) error {
	b := f.Buf
	cols := (b.W + 1) / 2
	rows := (b.H + 2) / 3
	cells := rows * cols
	if len(s.prev) != cells {
		s.prev = make([]sextCell, cells)
		s.havePrev = false
	}

	var out bytes.Buffer
	for cy := 0; cy < rows; cy++ {
		runStart := -1
		base := cy * cols
		for cx := 0; cx <= cols; cx++ {
			changed := false
			if cx < cols {
				cell := s.encodeCell(b, cx*2, cy*3)
				changed = !s.havePrev || s.prev[base+cx] != cell
				if changed {
					s.prev[base+cx] = cell
				}
			}
			if changed && runStart < 0 {
				runStart = cx
			}
			if runStart >= 0 && !changed {
				fmt.Fprintf(&out, "\x1b[%d;%dH", f.OriginRow+cy, f.OriginCol+runStart)
				for i := runStart; i < cx; i++ {
					s.emitCell(&out, s.prev[base+i])
					out.WriteRune(s.prev[base+i].ch)
				}
				runStart = -1
			}
		}
	}
	s.havePrev = true

	if out.Len() > 0 {
		out.WriteString("\x1b[0m")
		s.fgSet = false
		writeSync(w, func() { w.Write(out.Bytes()) })
	}
	return nil
}

// encodeCell approximates a 2x3 pixel block with the best (glyph, fg, bg)
// triple. Blocks with one color become a full block; two colors map exactly;
// more colors get the minimum-error pair.
func (s *Sextant) encodeCell(b *fb.Buffer, px, py int) sextCell {
	n := 0
	for r := 0; r < 3; r++ {
		for c := 0; c < 2; c++ {
			x, y := px+c, py+r
			if x >= b.W || y >= b.H {
				continue
			}
			k := pack(b.Pix[y*b.W+x])
			dup := false
			for i := 0; i < n; i++ {
				if s.colors[i] == k {
					s.counts[i]++
					dup = true
					break
				}
			}
			if !dup && n < 6 {
				s.colors[n] = k
				s.counts[n] = 1
				n++
			}
		}
	}
	if n == 0 {
		return sextCell{ch: ' '}
	}
	if n == 1 {
		return sextCell{fg: s.colors[0], bg: s.colors[0], ch: '█'}
	}

	bestErr := ^uint64(0)
	var bestFG, bestBG uint32
	var bestMask uint8
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			var err uint64
			var mask uint8
			for r := 0; r < 3; r++ {
				for c := 0; c < 2; c++ {
					x, y := px+c, py+r
					if x >= b.W || y >= b.H {
						continue
					}
					k := pack(b.Pix[y*b.W+x])
					di := dist2(k, s.colors[i])
					dj := dist2(k, s.colors[j])
					if di <= dj {
						mask |= 1 << uint8(r*2+c)
						err += uint64(di)
					} else {
						err += uint64(dj)
					}
				}
			}
			if err < bestErr {
				bestErr = err
				// bg = more frequent color (reads as ground), fg = the other
				if s.counts[i] >= s.counts[j] {
					bestBG, bestFG = s.colors[i], s.colors[j]
				} else {
					bestBG, bestFG = s.colors[j], s.colors[i]
				}
				bestMask = 0
				for r := 0; r < 3; r++ {
					for c := 0; c < 2; c++ {
						x, y := px+c, py+r
						if x >= b.W || y >= b.H {
							continue
						}
						k := pack(b.Pix[y*b.W+x])
						if dist2(k, bestFG) <= dist2(k, bestBG) {
							bestMask |= 1 << uint8(r*2+c)
						}
					}
				}
			}
		}
	}

	ch, swap := sextantGlyph(bestMask)
	if swap {
		bestFG, bestBG = bestBG, bestFG
	}
	return sextCell{fg: bestFG, bg: bestBG, ch: ch}
}

func (s *Sextant) emitCell(out *bytes.Buffer, k sextCell) {
	if !s.fgSet || s.lastFG != k.fg {
		fmt.Fprintf(out, "\x1b[38;2;%d;%d;%dm", k.fg>>16&0xff, k.fg>>8&0xff, k.fg&0xff)
		s.lastFG, s.fgSet = k.fg, true
	}
	if s.lastBG != k.bg {
		fmt.Fprintf(out, "\x1b[48;2;%d;%d;%dm", k.bg>>16&0xff, k.bg>>8&0xff, k.bg&0xff)
		s.lastBG = k.bg
	}
}

func (s *Sextant) Close(w io.Writer) error {
	fmt.Fprint(w, "\x1b[0m")
	s.fgSet = false
	return nil
}

var _ Backend = (*Sextant)(nil)
