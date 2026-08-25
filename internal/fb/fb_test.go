package fb

import (
	"image/color"
	"testing"
)

var (
	red   = color.RGBA{R: 255, A: 255}
	green = color.RGBA{G: 255, A: 255}
	clear = color.RGBA{}
)

func TestDamageTracking(t *testing.T) {
	b := NewBuffer(10, 10)
	if _, ok := b.Damage(); ok {
		t.Fatal("fresh buffer must be clean")
	}
	b.Set(3, 4, red)
	r, ok := b.Damage()
	if !ok || r.Dx() != 1 || r.Dy() != 1 {
		t.Fatalf("single Set = single-pixel damage, got %+v", r)
	}
	b.ResetDamage()
	b.Set(8, 9, green)
	b.Set(1, 2, green)
	r, _ = b.Damage()
	if r.Min.X != 1 || r.Min.Y != 2 || r.Max.X != 9 || r.Max.Y != 10 {
		t.Fatalf("damage must be union rect, got %+v", r)
	}
}

func TestBlitClipsAndAlphaKeys(t *testing.T) {
	b := NewBuffer(4, 4)
	b.Clear(clear)
	spr := NewSprite(2, 2, []color.RGBA{
		red, clear,
		clear, green,
	})
	b.Blit(-1, -1, spr)

	if b.Pix[0] != green {
		t.Fatalf("only visible alpha>0 pixel should land at (0,0): %+v", b.Pix[0])
	}
	for i, p := range b.Pix[1:] {
		if p != (color.RGBA{}) {
			t.Fatalf("pixel %d should stay empty, got %+v", i+1, p)
		}
	}
}

func TestBlitClippedRightEdge(t *testing.T) {
	b := NewBuffer(3, 3)
	b.Clear(clear)
	spr := NewSprite(2, 1, []color.RGBA{red, red})
	b.Blit(2, 1, spr)
	if b.Pix[1*3+2] != red {
		t.Fatal("left sprite column should clip into buffer")
	}
	if _, ok := b.Damage(); !ok {
		t.Fatal("blit must mark damage")
	}
}

func TestResizeMarksAll(t *testing.T) {
	b := NewBuffer(2, 2)
	b.ResetDamage()
	if !b.Resize(5, 5) {
		t.Fatal("resize with new dims returns true")
	}
	if b.Resize(5, 5) {
		t.Fatal("resize to same dims returns false")
	}
	if _, ok := b.Damage(); !ok {
		t.Fatal("resize must flag full damage")
	}
}
