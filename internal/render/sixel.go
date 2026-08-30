package render

import (
	"bytes"
	"fmt"
	"image/color"
	"io"

	"blitter/internal/fb"
)

// Sixel presents the framebuffer as a DEC sixel image: the whole canvas is
// quantized to a <=256-color palette each frame and encoded into six-row
// vertical bands with run-length compression.
//
// Fidelity note: unlike kitty's protocol, sixel has no cell-based placement,
// so on-screen size depends on how the terminal maps image pixels to cells.
type Sixel struct {
	cellW, cellH int

	// palette persists across frames: stable indices avoid re-emitting defs
	// (and visual re-mapping) unless the frame truly overflows the palette.
	palette map[uint32]uint8
	nColors uint8

	idxPix   []uint8
	defsBuf  bytes.Buffer
	lastDefs []byte

	payload bytes.Buffer
}

func NewSixel(cellW, cellH int) *Sixel {
	if cellW <= 0 || cellH <= 0 {
		cellW, cellH = 10, 20
	}
	pal := make(map[uint32]uint8, 64)
	pal[0] = 0 // index 0 reserved: some decoders special-case it
	return &Sixel{
		cellW:   cellW,
		cellH:   cellH,
		palette: pal,
		nColors: 1,
	}
}

func (s *Sixel) Name() string { return "sixel" }

func (s *Sixel) Init(w io.Writer) error { return nil }

func (s *Sixel) Invalidate() {}

func (s *Sixel) CellsFor(bufW, bufH int) (int, int) {
	return (bufW + s.cellW - 1) / s.cellW, (bufH + s.cellH - 1) / s.cellH
}

func (s *Sixel) Present(w io.Writer, f Frame) error {
	b := f.Buf
	defsChanged := s.buildPalette(b)

	// One quantization pass per frame; band encoding then reads indices only.
	if len(s.idxPix) != len(b.Pix) {
		s.idxPix = make([]uint8, len(b.Pix))
	}
	for i, px := range b.Pix {
		s.idxPix[i] = s.indexOf(px)
	}

	pl := &s.payload
	pl.Reset()
	fmt.Fprintf(pl, "\x1bP0;1;0q")
	if defsChanged {
		s.defsBuf.Reset()
		for i := uint8(0); i < s.nColors; i++ {
			r, g, bl := s.colorOf(i)
			fmt.Fprintf(&s.defsBuf, "#%d;2;%d;%d;%d", i, r*100/255, g*100/255, bl*100/255)
		}
		s.lastDefs = append(s.lastDefs[:0], s.defsBuf.Bytes()...)
		pl.Write(s.lastDefs)
	}

	bands := (b.H + 5) / 6
	masks := make([]uint8, b.W)
	for band := 0; band < bands; band++ {
		if band > 0 {
			pl.WriteByte('-')
		}
		y0 := band * 6
		rows := min(6, b.H-y0)
		for c := uint8(0); c < s.nColors; c++ {
			last := 0
			for x := 0; x < b.W; x++ {
				var m uint8
				for r := 0; r < rows; r++ {
					if s.idxPix[(y0+r)*b.W+x] == c {
						m |= 1 << r
					}
				}
				masks[x] = m
				if m != 0 {
					last = x + 1
				}
			}
			fmt.Fprintf(pl, "#%d", c)
			s.writeRuns(pl, masks[:last])
			// The sixel column pointer is continuous within a band; return
			// to column 0 so the next color section starts at the left edge.
			if c < s.nColors-1 {
				pl.WriteByte('$')
			}
		}
	}
	pl.WriteString("\x1b\\")

	writeSync(w, func() {
		fmt.Fprintf(w, "\x1b[%d;%dH", f.OriginRow, f.OriginCol)
		w.Write(pl.Bytes())
	})
	return nil
}

func (s *Sixel) Close(w io.Writer) error { return nil }

var _ Backend = (*Sixel)(nil)

// buildPalette merges new colors into the persistent palette. Returns true
// when the definition block must be re-emitted (new colors, or a full
// rebuild after overflow).
func (s *Sixel) buildPalette(b *fb.Buffer) bool {
	changed := false
	for _, px := range b.Pix {
		k := pack(px)
		if _, ok := s.palette[k]; ok {
			continue
		}
		if s.nColors >= 255 {
			// overflow: rebuild the palette from this frame's colors only
			clear(s.palette)
			s.palette[0] = 0 // index 0 stays reserved
			s.nColors = 1
			for _, p2 := range b.Pix {
				k2 := pack(p2)
				if _, ok := s.palette[k2]; !ok && s.nColors < 255 {
					s.palette[k2] = s.nColors
					s.nColors++
				}
			}
			return true
		}
		s.palette[k] = s.nColors
		s.nColors++
		changed = true
	}
	return changed
}

func (s *Sixel) indexOf(px color.RGBA) uint8 {
	if idx, ok := s.palette[pack(px)]; ok {
		return idx
	}
	return s.nearest(px)
}

func (s *Sixel) nearest(px color.RGBA) uint8 {
	target := pack(px)
	best, bestDist := uint8(0), ^uint32(0)
	for k, idx := range s.palette {
		d := dist2(k, target)
		if d < bestDist {
			bestDist, best = d, idx
		}
	}
	return best
}

func (s *Sixel) writeRuns(out *bytes.Buffer, masks []uint8) {
	for i := 0; i < len(masks); {
		v := masks[i]
		n := 1
		for i+n < len(masks) && masks[i+n] == v && n < 65535 {
			n++
		}
		if n > 3 {
			fmt.Fprintf(out, "!%d%c", n, v+'?')
		} else {
			for j := 0; j < n; j++ {
				out.WriteByte(v + '?')
			}
		}
		i += n
	}
}

func (s *Sixel) colorOf(idx uint8) (r, g, b int) {
	for k, v := range s.palette {
		if v == idx {
			return int(k >> 16 & 0xff), int(k >> 8 & 0xff), int(k & 0xff)
		}
	}
	return 0, 0, 0
}

func dist2(a, b uint32) uint32 {
	dr := int32(a>>16&0xff) - int32(b>>16&0xff)
	dg := int32(a>>8&0xff) - int32(b>>8&0xff)
	dbl := int32(a&0xff) - int32(b&0xff)
	return uint32(dr*dr + dg*dg + dbl*dbl)
}
