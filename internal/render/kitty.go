package render

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"

	"blitter/internal/fb"
)

const apcChunk = 4096

// kittyPNG favors encode latency over size: these frames live for one screen
// refresh, so speed beats ratio on a local pipe.
var kittyPNG = png.Encoder{CompressionLevel: png.BestSpeed}

// Kitty presents the framebuffer through the kitty graphics protocol as a
// real pixel image. Each frame is transmitted once as PNG with an image ID,
// placed at the canvas origin scaled to the cell footprint, and the previous
// frame's image is deleted after the new placement covers it (no flicker).
type Kitty struct {
	cellW, cellH int // queried terminal cell size in pixels

	nextID uint32
	lastID uint32

	raw    []byte
	pngBuf bytes.Buffer

	// paletted-path scratch: exact-color quantization when the frame has
	// <=256 distinct colors (typical pixel art) — much smaller PNGs that
	// encode faster than RGBA.
	pal    map[uint32]uint8
	idxPix []uint8
	cpal   color.Palette
}

func NewKitty(cellW, cellH int) *Kitty {
	if cellW <= 0 || cellH <= 0 {
		cellW, cellH = 10, 20
	}
	return &Kitty{
		cellW:  cellW,
		cellH:  cellH,
		nextID: 1,
		pal:    make(map[uint32]uint8, 64),
	}
}

func (k *Kitty) Name() string { return "kitty-graphics" }

func (k *Kitty) Init(w io.Writer) error { return nil }

func (k *Kitty) Invalidate() {}

// CellsFor converts buffer pixel dimensions to terminal cell coverage.
func (k *Kitty) CellsFor(bufW, bufH int) (int, int) {
	return (bufW + k.cellW - 1) / k.cellW, (bufH + k.cellH - 1) / k.cellH
}

func (k *Kitty) Present(w io.Writer, f Frame) error {
	b := f.Buf
	id := k.nextID
	k.nextID++

	k.pngBuf.Reset()
	if img, ok := k.palettedImage(b); ok {
		if err := kittyPNG.Encode(&k.pngBuf, img); err != nil {
			return fmt.Errorf("kitty: encode paletted frame: %w", err)
		}
	} else {
		k.raw = append(k.raw[:0], make([]byte, b.W*b.H*4)...)
		i := 0
		for _, c := range b.Pix {
			k.raw[i] = c.R
			k.raw[i+1] = c.G
			k.raw[i+2] = c.B
			k.raw[i+3] = c.A
			i += 4
		}
		img := &image.RGBA{
			Pix:    k.raw,
			Stride: b.W * 4,
			Rect:   image.Rect(0, 0, b.W, b.H),
		}
		if err := kittyPNG.Encode(&k.pngBuf, img); err != nil {
			return fmt.Errorf("kitty: encode frame: %w", err)
		}
	}

	payload := base64.StdEncoding.EncodeToString(k.pngBuf.Bytes())
	for len(payload) > apcChunk {
		if _, err := fmt.Fprintf(w, "\x1b_Ga=t,i=%d,f=100,q=2,m=1;%s\x1b\\",
			id, payload[:apcChunk]); err != nil {
			return err
		}
		payload = payload[apcChunk:]
	}
	if _, err := fmt.Fprintf(w, "\x1b_Ga=t,i=%d,f=100,q=2,m=0;%s\x1b\\", id, payload); err != nil {
		return err
	}

	// Place at cursor origin scaled to cell footprint, then retire previous image.
	writeSync(w, func() {
		fmt.Fprintf(w, "\x1b[%d;%dH\x1b_Ga=p,i=%d,p=%d,c=%d,r=%d,q=2\x1b\\",
			f.OriginRow, f.OriginCol, id, id, f.CellsW, f.CellsH)
		if k.lastID != 0 {
			fmt.Fprintf(w, "\x1b_Ga=d,d=i,i=%d,q=2\x1b\\", k.lastID)
		}
	})
	k.lastID = id
	return nil
}

func (k *Kitty) Close(w io.Writer) error {
	_, err := fmt.Fprint(w, "\x1b_Ga=d,d=a,q=2\x1b\\")
	return err
}

// palettedImage quantizes the buffer to its exact color set. Returns
// ok=false when the frame exceeds 256 colors (caller falls back to RGBA).
func (k *Kitty) palettedImage(b *fb.Buffer) (*image.Paletted, bool) {
	clear(k.pal)
	n := uint8(0)
	overflow := false
	for _, c := range b.Pix {
		key := uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B)
		if _, ok := k.pal[key]; ok {
			continue
		}
		if n == 255 {
			overflow = true
			break
		}
		k.pal[key] = n
		n++
	}
	if overflow {
		return nil, false
	}

	if cap(k.idxPix) < len(b.Pix) {
		k.idxPix = make([]uint8, len(b.Pix))
	}
	k.idxPix = k.idxPix[:len(b.Pix)]
	k.cpal = k.cpal[:0]
	k.cpal = append(k.cpal, color.RGBA{}) // index 0 placeholder, replaced below
	for key, idx := range k.pal {
		for uint8(len(k.cpal)) <= idx {
			k.cpal = append(k.cpal, color.RGBA{})
		}
		k.cpal[idx] = color.RGBA{
			R: uint8(key >> 16), G: uint8(key >> 8), B: uint8(key), A: 255,
		}
	}
	for i, c := range b.Pix {
		key := uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B)
		k.idxPix[i] = k.pal[key]
	}
	return &image.Paletted{
		Pix:     k.idxPix,
		Stride:  b.W,
		Rect:    image.Rect(0, 0, b.W, b.H),
		Palette: k.cpal,
	}, true
}

var _ Backend = (*Kitty)(nil)

var _ = color.RGBA{}
