package fb

import (
	"image/color"
	"testing"
)

func TestSceneParallaxAndOrder(t *testing.T) {
	dst := NewBuffer(10, 4)
	dst.Clear(color.RGBA{A: 255})

	back := NewLayer(4, 2, 0.25)
	back.Buf.Clear(color.RGBA{R: 255, A: 255})
	front := NewLayer(4, 2, 0.5)
	front.X = 6
	front.Y = 1
	front.Buf.Clear(color.RGBA{G: 255, A: 255})

	sc := NewScene()
	sc.Add(back)
	sc.Add(front)

	// camX=8, camY=0:
	//   back screen x = 0 - 8*0.25 = -2 -> visible columns 2..5
	//   front screen x = 6 - 8*0.5 = 2, y = 1
	if got := sc.Layers(); got != 2 {
		t.Fatalf("want 2 layers, got %d", got)
	}
	sc.Draw(dst, 8, 0)

	if dst.Pix[1*10+3] != (color.RGBA{G: 255, A: 255}) {
		t.Fatalf("front layer must land at (3,1): %+v", dst.Pix[1*10+3])
	}
	if dst.Pix[0] != (color.RGBA{R: 255, A: 255}) {
		t.Fatalf("back layer should cover top-left: %+v", dst.Pix[0])
	}
}

func TestLayerVisibilityToggle(t *testing.T) {
	dst := NewBuffer(4, 4)
	dst.Clear(color.RGBA{A: 255})
	l := NewLayer(4, 4, 0)
	l.Buf.Clear(color.RGBA{R: 9, G: 9, B: 9, A: 255})
	sc := NewScene()
	sc.Add(l)

	l.Visible = false
	sc.Draw(dst, 0, 0)
	if dst.Pix[0] != (color.RGBA{A: 255}) {
		t.Fatal("invisible layer must not draw")
	}

	dst.ResetDamage()
	l.Visible = true
	sc.Draw(dst, 0, 0)
	if dst.Pix[0] != (color.RGBA{R: 9, G: 9, B: 9, A: 255}) {
		t.Fatal("visible layer must draw")
	}
}

func TestBlitRawClipsNegative(t *testing.T) {
	dst := NewBuffer(4, 2)
	dst.Clear(color.RGBA{A: 255})
	src := NewBuffer(4, 4)
	src.Clear(color.RGBA{B: 255, A: 255})
	dst.BlitRaw(-2, -1, src) // bottom-right quadrant of src lands

	if dst.Pix[0] != (color.RGBA{B: 255, A: 255}) {
		t.Fatal("src(2,1) should land at dst(0,0)")
	}
	if _, ok := dst.Damage(); !ok {
		t.Fatal("blit must mark damage")
	}
}

func TestTilemapSolidityAndDraw(t *testing.T) {
	set := NewTileSet(16)
	sprID := set.Add(NewSprite(16, 16, solidPix(16, red)), true)
	tm := NewTileMap(3, 3, set)
	tm.SetAt(1, 1, sprID)

	if !tm.SolidAt(20, 20) { // inside tile (1,1)
		t.Fatal("solid tile pixel reported non-solid")
	}
	if tm.SolidAt(5, 5) { // tile (0,0) is air
		t.Fatal("air tile reported solid")
	}
	if !tm.SolidAt(-1, 5) || !tm.SolidAt(100, 100) {
		t.Fatal("out-of-bounds must be solid")
	}

	dst := NewBuffer(32, 32)
	dst.Clear(clear)
	tm.Draw(dst, 16, 16) // view starts at tile column/row 1

	if dst.Pix[0] == (color.RGBA{}) {
		t.Fatal("tile under viewport origin should be drawn at (0,0)")
	}
	if _, dirty := dst.Damage(); !dirty {
		t.Fatal("draw must mark damage")
	}
}

func solidPix(n int, c color.RGBA) []color.RGBA {
	pix := make([]color.RGBA, n*n)
	for i := range pix {
		pix[i] = c
	}
	return pix
}
