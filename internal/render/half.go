package render

import (
	"bytes"
	"fmt"
	"image/color"
	"io"
)

const halfGlyph = '▀' // upper half block: fg = top pixel, bg = bottom pixel

type cellKey struct {
	fg, bg uint32 // 0x00RRGGBB
}

// Half presents the framebuffer as truecolor half-block cells, emitting only
// cells whose pixels changed since the previous frame.
type Half struct {
	prev     []cellKey
	havePrev bool

	lastFG uint32
	lastBG uint32
	fgSet  bool
}

func NewHalf() *Half {
	return &Half{lastFG: ^uint32(0), lastBG: ^uint32(0)}
}

func (h *Half) Name() string { return "half-block" }

func (h *Half) Init(w io.Writer) error { return nil }

func (h *Half) Invalidate() {
	h.havePrev = false
	h.lastFG = ^uint32(0)
	h.lastBG = ^uint32(0)
	h.fgSet = false
}

func (h *Half) CellsFor(bufW, bufH int) (int, int) {
	return bufW, (bufH + 1) / 2
}

func (h *Half) Present(w io.Writer, f Frame) error {
	b := f.Buf
	rows := (b.H + 1) / 2
	cells := rows * b.W
	if len(h.prev) != cells {
		h.prev = make([]cellKey, cells)
		h.havePrev = false
	}

	var out bytes.Buffer
	for y := 0; y < rows; y++ {
		base := y * b.W
		runStart := -1
		for x := 0; x <= b.W; x++ {
			changed := false
			if x < b.W {
				top := pack(b.Pix[(2*y)*b.W+x])
				bot := top
				if 2*y+1 < b.H {
					bot = pack(b.Pix[(2*y+1)*b.W+x])
				}
				key := cellKey{fg: top, bg: bot}
				changed = !h.havePrev || h.prev[base+x] != key
				if changed {
					h.prev[base+x] = key
				}
			}
			if changed && runStart < 0 {
				runStart = x
			}
			if runStart >= 0 && !changed {
				fmt.Fprintf(&out, "\x1b[%d;%dH", f.OriginRow+y, f.OriginCol+runStart)
				for i := runStart; i < x; i++ {
					h.emitCell(&out, h.prev[base+i])
					out.WriteRune(halfGlyph)
				}
				runStart = -1
			}
		}
	}
	h.havePrev = true

	if out.Len() > 0 {
		out.WriteString("\x1b[0m")
		h.fgSet = false
		writeSync(w, func() {
			w.Write(out.Bytes())
		})
	}
	return nil
}

func (h *Half) emitCell(out *bytes.Buffer, k cellKey) {
	if !h.fgSet || h.lastFG != k.fg {
		fmt.Fprintf(out, "\x1b[38;2;%d;%d;%dm", k.fg>>16&0xff, k.fg>>8&0xff, k.fg&0xff)
		h.lastFG, h.fgSet = k.fg, true
	}
	if h.lastBG != k.bg {
		fmt.Fprintf(out, "\x1b[48;2;%d;%d;%dm", k.bg>>16&0xff, k.bg>>8&0xff, k.bg&0xff)
		h.lastBG = k.bg
	}
}

func pack(c color.RGBA) uint32 {
	return uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B)
}

func (h *Half) Close(w io.Writer) error {
	fmt.Fprint(w, "\x1b[0m")
	h.fgSet = false
	return nil
}

var _ Backend = (*Half)(nil)
