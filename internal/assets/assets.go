// Package assets loads spritesheet assets: a PNG plus a JSON sidecar
// describing named sprite frame rectangles.
//
// Meta format:
//
//	{"image": "sheet.png", "sprites": {"walk": [{"x":0,"y":0,"w":16,"h":16}, ...]}}
package assets

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"io/fs"

	"blitter/internal/fb"
)

type frame struct {
	X, Y, W, H int
}

type sheetMeta struct {
	Image   string             `json:"image"`
	Sprites map[string][]frame `json:"sprites"`
}

// LoadSheet reads metaPath (JSON) from fsys, decodes the referenced PNG,
// and returns named sprite frame lists. Unknown image paths and zero-size
// frames are errors.
func LoadSheet(fsys fs.FS, metaPath string) (map[string][]*fb.Sprite, error) {
	metaRaw, err := fs.ReadFile(fsys, metaPath)
	if err != nil {
		return nil, fmt.Errorf("assets: read meta: %w", err)
	}
	var meta sheetMeta
	if err := json.Unmarshal(metaRaw, &meta); err != nil {
		return nil, fmt.Errorf("assets: parse meta: %w", err)
	}
	if meta.Image == "" {
		return nil, fmt.Errorf("assets: meta %q has no image", metaPath)
	}
	imgRaw, err := fs.ReadFile(fsys, meta.Image)
	if err != nil {
		return nil, fmt.Errorf("assets: read image: %w", err)
	}
	img, _, err := image.Decode(bytes.NewReader(imgRaw))
	if err != nil {
		return nil, fmt.Errorf("assets: decode image: %w", err)
	}

	out := make(map[string][]*fb.Sprite, len(meta.Sprites))
	for name, frames := range meta.Sprites {
		if len(frames) == 0 {
			return nil, fmt.Errorf("assets: sprite %q has no frames", name)
		}
		sprites := make([]*fb.Sprite, len(frames))
		for i, f := range frames {
			if f.W <= 0 || f.H <= 0 {
				return nil, fmt.Errorf("assets: sprite %q frame %d has bad size", name, i)
			}
			sprites[i] = sliceSprite(img, f.X, f.Y, f.W, f.H)
		}
		out[name] = sprites
	}
	return out, nil
}

func sliceSprite(img image.Image, x, y, w, h int) *fb.Sprite {
	pix := make([]color.RGBA, w*h)
	b := img.Bounds()
	for yy := 0; yy < h; yy++ {
		for xx := 0; xx < w; xx++ {
			r, g, bl, a := img.At(b.Min.X+x+xx, b.Min.Y+y+yy).RGBA()
			pix[yy*w+xx] = color.RGBA{
				R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(bl >> 8), A: uint8(a >> 8),
			}
		}
	}
	return fb.NewSprite(w, h, pix)
}
