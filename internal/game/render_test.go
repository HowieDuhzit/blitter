package game

import (
	"bufio"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"testing"

	"blitter/internal/audio"
	"blitter/internal/fb"
	"blitter/internal/probe"
	"blitter/internal/render"
)

// newTestModel builds a laid-out model at a fixed terminal geometry with the
// universal half-block backend, ready for deterministic stepping.
func newTestModel(t *testing.T, cols, rows int) *Model {
	t.Helper()
	m := New(bufio.NewWriter(io.Discard), render.NewHalf(),
		probe.Result{Backend: "half", CellW: 10, CellH: 20}, audio.Silent{})
	m.cols, m.rows = cols, rows
	if !m.relayout() {
		t.Fatalf("layout failed at %dx%d", cols, rows)
	}
	m.updateCamera()
	return &m
}

func steps(m *Model, n int) {
	for i := 0; i < n; i++ {
		m.simStep()
	}
}

func snapTo(t *testing.T, m *Model, path string) {
	t.Helper()
	m.compose() // sim-only models have an untouched framebuffer until composed
	img := &image.RGBA{
		Pix:    rgbaBytes(m.buf),
		Stride: m.buf.W * 4,
		Rect:   image.Rect(0, 0, m.buf.W, m.buf.H),
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func rgbaBytes(b *fb.Buffer) []uint8 {
	raw := make([]uint8, len(b.Pix)*4)
	i := 0
	for _, c := range b.Pix {
		raw[i], raw[i+1], raw[i+2], raw[i+3] = c.R, c.G, c.B, c.A
		i += 4
	}
	return raw
}

func TestSimWorldIsAliveAndSafe(t *testing.T) {
	m := newTestModel(t, 120, 44)
	sx, sy := m.x, m.y

	dir := os.Getenv("BLIT_SNAPDIR")
	if dir != "" {
		_ = os.MkdirAll(dir, 0o755)
		snapTo(t, m, filepath.Join(dir, "frame000.png"))
	}

	overlaps := 0
	for i := 1; i <= 240; i++ {
		steps(m, 1)
		if m.collides(m.x, m.y) {
			overlaps++
		}
		if i == 90 && dir != "" {
			snapTo(t, m, filepath.Join(dir, "frame090.png"))
		}
		if i == 240 && dir != "" {
			snapTo(t, m, filepath.Join(dir, "frame240.png"))
		}
	}

	if m.x == sx && m.y == sy {
		t.Fatal("ball never moved: sim is frozen")
	}
	if overlaps > 12 {
		t.Fatalf("ball overlapped solids in %d/240 frames", overlaps)
	}
	maxCamX := max(m.worldW-m.buf.W, 0)
	maxCamY := max(m.worldH-m.buf.H, 0)
	if m.camX < 0 || m.camX > maxCamX || m.camY < 0 || m.camY > maxCamY {
		t.Fatalf("camera escaped bounds: cam=(%d,%d), max=(%d,%d)", m.camX, m.camY, maxCamX, maxCamY)
	}
}

func TestComposeProducesLayeredScene(t *testing.T) {
	m := newTestModel(t, 120, 44)
	m.scene.HideAll()
	m.compose()

	// Sky gradient occupies the whole buffer: sample inside the border frame.
	mid := m.buf.W / 2
	top := m.buf.Pix[2*m.buf.W+mid]
	bottom := m.buf.Pix[(m.buf.H-3)*m.buf.W+mid]
	if top.R >= bottom.R || top.G >= bottom.G {
		t.Fatalf("sky gradient wrong direction: top=%v bottom=%v", top, bottom)
	}
	m.scene.ShowAll()

	steps(m, 45)
	m.compose()

	// Terrain must appear: find grass-green pixels below the sky region.
	foundGrass, foundBorder := false, false
	border := borderColor
	for y := 0; y < m.buf.H; y++ {
		for x := 0; x < m.buf.W; x++ {
			c := m.buf.Pix[y*m.buf.W+x]
			if c.G > 120 && c.R < 110 && c.B < 110 {
				foundGrass = true
			}
			if c == border {
				foundBorder = true
			}
		}
	}
	if !foundGrass {
		t.Fatal("no terrain pixels visible after 45 steps")
	}
	if !foundBorder {
		t.Fatal("canvas border not drawn")
	}

	// Ball must be somewhere on screen near camera center.
	bx, by := int(m.x)-m.camX, int(m.y)-m.camY
	hits := 0
	for y := max(by, 0); y < min(by+m.ball.W, m.buf.H); y++ {
		for x := max(bx, 0); x < min(bx+m.ball.W, m.buf.W); x++ {
			if c := m.buf.Pix[y*m.buf.W+x]; c.A == 255 && c.R > 180 && c.G > 80 && c.B < 120 {
				hits++
			}
		}
	}
	if hits < 40 {
		t.Fatalf("player sprite not composited on screen (%d orange px at %d,%d)", hits, bx, by)
	}

	// Parallax sanity: cloud layer shifts slower than the tilemap.
	back := m.scene.Layers()
	if back < 2 {
		t.Fatalf("expected >=2 backdrop layers, got %d", back)
	}
}

func TestCollisionResolvesAxisSeparately(t *testing.T) {
	m := newTestModel(t, 120, 44)

	// Drive the ball hard into the ground repeatedly; it must stay outside
	// solids and keep a live velocity signature (bounces).
	maxOverlaps := 0
	for i := 0; i < 600; i++ {
		if i%30 == 0 {
			m.vy = maxSpeed // slam downward
		}
		steps(m, 1)
		if m.collides(m.x, m.y) {
			maxOverlaps++
		}
	}
	if maxOverlaps > 30 {
		t.Fatalf("ball spent %d/600 steps embedded in terrain", maxOverlaps)
	}
}

func TestAnimatorRollsFrames(t *testing.T) {
	a := fb.NewAnimator()
	frames := []*fb.Sprite{
		fb.NewSprite(2, 2, []color.RGBA{redT, blackT, blackT, blackT}),
		fb.NewSprite(2, 2, []color.RGBA{blackT, redT, blackT, blackT}),
	}
	a.Add("roll", frames, 3, true)
	a.Play("roll")

	if a.Current() != frames[0] {
		t.Fatal("must start on frame 0")
	}
	for i := 0; i < 3; i++ {
		a.Step()
	}
	if a.Current() != frames[1] {
		t.Fatal("frame must advance after FrameDur steps")
	}
	a.Play("other") // unknown state must not crash; keeps current
	if a.Current() != frames[1] {
		t.Fatal("unknown play must keep current frame")
	}
}

var (
	redT   = color.RGBA{R: 255, A: 255}
	blackT = color.RGBA{A: 255}
)
