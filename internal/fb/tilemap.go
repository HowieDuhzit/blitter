package fb

// Tilemap is a grid of tile indices rendered from a shared TileSet.
// Index 0 is air (not drawn, not solid).
type Tilemap struct {
	W, H  int // size in tiles
	Tiles []uint16
	Set   *TileSet
}

const Air = 0

// TileSet holds same-sized tile sprites; index 0 must stay empty.
type TileSet struct {
	Size  int // tiles are Size x Size pixels
	Solid map[uint16]bool
	Tiles []*Sprite
}

func NewTileSet(size int) *TileSet {
	// Index 0 is reserved for air; the first registered tile gets ID 1.
	return &TileSet{Size: size, Solid: map[uint16]bool{}, Tiles: make([]*Sprite, 1)}
}

func (ts *TileSet) Add(spr *Sprite, solid bool) uint16 {
	ts.Tiles = append(ts.Tiles, spr)
	idx := uint16(len(ts.Tiles) - 1)
	if solid {
		ts.Solid[idx] = true
	}
	return idx
}

func NewTileMap(w, h int, set *TileSet) *Tilemap {
	return &Tilemap{W: w, H: h, Tiles: make([]uint16, w*h), Set: set}
}

func (tm *Tilemap) At(tx, ty int) uint16 {
	if tx < 0 || ty < 0 || tx >= tm.W || ty >= tm.H {
		return Air
	}
	return tm.Tiles[ty*tm.W+tx]
}

func (tm *Tilemap) SetAt(tx, ty int, v uint16) {
	if tx < 0 || ty < 0 || tx >= tm.W || ty >= tm.H {
		return
	}
	tm.Tiles[ty*tm.W+tx] = v
}

// SolidAt reports whether the pixel (px, py) in map space lands on a solid
// tile. Out-of-bounds counts as solid so entities can't leave the world.
func (tm *Tilemap) SolidAt(px, py int) bool {
	if px < 0 || py < 0 || px >= tm.W*tm.Set.Size || py >= tm.H*tm.Set.Size {
		return true
	}
	return tm.Set.Solid[tm.At(px/tm.Set.Size, py/tm.Set.Size)]
}

// Draw blits all tiles intersecting the viewport (viewX, viewY, dst dims)
// into dst. Only visible-range tiles are touched.
func (tm *Tilemap) Draw(dst *Buffer, viewX, viewY int) {
	s := tm.Set.Size
	tx0 := max(viewX/s, 0)
	ty0 := max(viewY/s, 0)
	tx1 := min((viewX+dst.W)/s+1, tm.W)
	ty1 := min((viewY+dst.H)/s+1, tm.H)

	for ty := ty0; ty < ty1; ty++ {
		for tx := tx0; tx < tx1; tx++ {
			idx := tm.Tiles[ty*tm.W+tx]
			if idx == Air || int(idx) >= len(tm.Set.Tiles) {
				continue
			}
			dst.Blit(tx*s-viewX, ty*s-viewY, tm.Set.Tiles[idx])
		}
	}
}
