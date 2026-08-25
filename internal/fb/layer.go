package fb

// Layer is one drawable plane in a scene: a buffer positioned in world space
// that follows the camera at a reduced rate (parallax < 1) or locked to it.
type Layer struct {
	Buf *Buffer

	// X, Y anchor the layer's origin in world coordinates.
	X, Y int

	// Parallax scales how much of the camera motion applies to this layer.
	// 1.0 = world-locked, 0.0 = screen-fixed, 0.5 = half-speed.
	Parallax float64

	Visible bool
}

func NewLayer(w, h int, parallax float64) *Layer {
	return &Layer{Buf: NewBuffer(w, h), Parallax: parallax, Visible: true}
}

// Scene is an ordered set of layers drawn back-to-front onto a destination.
type Scene struct {
	layers []*Layer
}

func NewScene() *Scene { return &Scene{} }

// Add appends a layer on top of everything added before it.
func (sc *Scene) Add(l *Layer) {
	sc.layers = append(sc.layers, l)
}

// Draw composites all visible layers onto dst using the given camera origin.
// screenPos = layer.Pos - cam*parallax.
func (sc *Scene) Draw(dst *Buffer, camX, camY int) {
	for _, l := range sc.layers {
		if !l.Visible || l.Buf == nil {
			continue
		}
		sx := l.X - int(float64(camX)*l.Parallax)
		sy := l.Y - int(float64(camY)*l.Parallax)
		dst.BlitRaw(sx, sy, l.Buf)
	}
}

// Layers returns the number of layers (for HUD/debug).
func (sc *Scene) Layers() int { return len(sc.layers) }

// HideAll makes every layer invisible (e.g. for sky-only tests).
func (sc *Scene) HideAll() {
	for _, l := range sc.layers {
		l.Visible = false
	}
}

// ShowAll makes every layer visible again.
func (sc *Scene) ShowAll() {
	for _, l := range sc.layers {
		l.Visible = true
	}
}
