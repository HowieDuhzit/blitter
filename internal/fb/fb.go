// Package fb implements the engine framebuffer: an RGBA pixel buffer with
// damage tracking and alpha-keyed sprite blitting.
package fb

import (
	"image"
	"image/color"
)

// Buffer is a WxH RGBA pixel surface. Pixels are straight (non-premultiplied);
// alpha 0 means fully transparent for blitting purposes.
type Buffer struct {
	W, H int
	Pix  []color.RGBA

	dirty                  bool
	minX, minY, maxX, maxY int
}

func NewBuffer(w, h int) *Buffer {
	b := &Buffer{W: w, H: h, Pix: make([]color.RGBA, max(0, w*h))}
	b.ResetDamage()
	return b
}

// Resize reallocates the buffer. Returns true if dimensions changed.
func (b *Buffer) Resize(w, h int) bool {
	if w == b.W && h == b.H {
		return false
	}
	b.W, b.H = w, h
	b.Pix = make([]color.RGBA, max(0, w*h))
	b.MarkAll()
	return true
}

func (b *Buffer) Clear(c color.RGBA) {
	for i := range b.Pix {
		b.Pix[i] = c
	}
	b.MarkAll()
}

func (b *Buffer) Set(x, y int, c color.RGBA) {
	if x < 0 || y < 0 || x >= b.W || y >= b.H {
		return
	}
	b.Pix[y*b.W+x] = c
	b.mark(x, y)
}

func (b *Buffer) FillRect(x, y, w, h int, c color.RGBA) {
	for yy := y; yy < y+h; yy++ {
		for xx := x; xx < x+w; xx++ {
			b.Set(xx, yy, c)
		}
	}
}

// Blit alpha-keys sprite pixels onto the buffer at (x, y), clipped to bounds.
func (b *Buffer) Blit(x, y int, s *Sprite) {
	for sy := 0; sy < s.H; sy++ {
		dy := y + sy
		if dy < 0 || dy >= b.H {
			continue
		}
		row := s.Pix[sy*s.W : (sy+1)*s.W]
		for sx := 0; sx < s.W; sx++ {
			dx := x + sx
			if dx < 0 || dx >= b.W {
				continue
			}
			c := row[sx]
			if c.A == 0 {
				continue
			}
			b.Pix[dy*b.W+dx] = c
			b.mark(dx, dy)
		}
	}
}

// BlitRaw alpha-keys an entire source buffer onto this one at (x, y),
// clipped to bounds. Used by the scene compositor for layer stacking.
func (b *Buffer) BlitRaw(x, y int, src *Buffer) {
	for sy := 0; sy < src.H; sy++ {
		dy := y + sy
		if dy < 0 || dy >= b.H {
			continue
		}
		row := src.Pix[sy*src.W : (sy+1)*src.W]
		base := dy*b.W + x
		for sx := 0; sx < src.W; sx++ {
			dx := x + sx
			if dx < 0 || dx >= b.W {
				continue
			}
			c := row[sx]
			if c.A == 0 {
				continue
			}
			b.Pix[base+sx] = c
			b.mark(dx, dy)
		}
	}
}

func (b *Buffer) mark(x, y int) {
	if !b.dirty {
		b.dirty = true
		b.minX, b.maxX = x, x
		b.minY, b.maxY = y, y
		return
	}
	if x < b.minX {
		b.minX = x
	}
	if x > b.maxX {
		b.maxX = x
	}
	if y < b.minY {
		b.minY = y
	}
	if y > b.maxY {
		b.maxY = y
	}
}

// MarkAll flags every pixel as damaged.
func (b *Buffer) MarkAll() {
	if len(b.Pix) == 0 {
		b.dirty = false
		return
	}
	b.dirty = true
	b.minX, b.minY = 0, 0
	b.maxX, b.maxY = b.W-1, b.H-1
}

// ResetDamage clears the damage region without touching pixels.
func (b *Buffer) ResetDamage() { b.dirty = false }

// Damage returns the union rect of all changes since the last reset.
func (b *Buffer) Damage() (image.Rectangle, bool) {
	if !b.dirty {
		return image.Rectangle{}, false
	}
	return image.Rect(b.minX, b.minY, b.maxX+1, b.maxY+1), true
}

// Sprite is a standalone RGBA image that can be blitted onto a Buffer.
type Sprite struct {
	W, H int
	Pix  []color.RGBA
}

func NewSprite(w, h int, pix []color.RGBA) *Sprite {
	return &Sprite{W: w, H: h, Pix: pix}
}

// SpriteFromImage converts any image into a straight-alpha Sprite.
func SpriteFromImage(img image.Image) *Sprite {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	pix := make([]color.RGBA, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, bb, a := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			pix[y*w+x] = color.RGBA{
				R: uint8(r >> 8),
				G: uint8(g >> 8),
				B: uint8(bb >> 8),
				A: uint8(a >> 8),
			}
		}
	}
	return &Sprite{W: w, H: h, Pix: pix}
}
