package assets

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
	"testing/fstest"
)

var (
	redT   = color.RGBA{R: 255, A: 255}
	greenT = color.RGBA{G: 255, A: 255}
	blueT  = color.RGBA{B: 255, A: 255}
)

func TestLoadSheetSlicesFrames(t *testing.T) {
	// 4x2 grid of 2x2 cells, each a distinct solid color.
	img := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	set := func(x, y int, c color.RGBA) {
		img.Set(x, y, c)
	}
	set(0, 0, redT)
	set(1, 0, redT)
	set(0, 1, redT)
	set(1, 1, redT)
	set(2, 0, greenT)
	set(3, 0, greenT)
	set(2, 1, greenT)
	set(3, 1, greenT)
	set(0, 2, blueT)
	set(1, 2, blueT)
	set(0, 3, blueT)
	set(1, 3, blueT)

	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	meta := []byte(`{
		"image": "sheet.png",
		"sprites": {
			"walk": [{"x":0,"y":0,"w":2,"h":2},{"x":2,"y":0,"w":2,"h":2}],
			"idle": [{"x":0,"y":2,"w":2,"h":2}]
		}
	}`)
	fsys := fstest.MapFS{
		"sheet.json": &fstest.MapFile{Data: meta},
		"sheet.png":  &fstest.MapFile{Data: pngBuf.Bytes()},
	}

	sheets, err := LoadSheet(fsys, "sheet.json")
	if err != nil {
		t.Fatal(err)
	}
	if got := len(sheets["walk"]); got != 2 {
		t.Fatalf("walk frames=%d want 2", got)
	}
	f0 := sheets["walk"][0]
	if f0.Pix[0] != redT || f0.Pix[3] != redT {
		t.Fatalf("walk frame 0 should be red, got %v", f0.Pix)
	}
	f1 := sheets["walk"][1]
	if f1.Pix[0] != greenT {
		t.Fatalf("walk frame 1 should be green, got %v", f1.Pix)
	}
	if sheets["idle"][0].Pix[0] != blueT {
		t.Fatal("idle frame should be blue")
	}
}

func TestLoadSheetRejectsBadMeta(t *testing.T) {
	fsys := fstest.MapFS{
		"bad.json": &fstest.MapFile{Data: []byte(`{"sprites":{}}`)},
	}
	if _, err := LoadSheet(fsys, "bad.json"); err == nil {
		t.Fatal("meta without image must error")
	}
	fsys2 := fstest.MapFS{
		"bad.json": &fstest.MapFile{Data: []byte(`not json`)},
	}
	if _, err := LoadSheet(fsys2, "bad.json"); err == nil {
		t.Fatal("invalid json must error")
	}
}
