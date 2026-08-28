// Package render defines the presenter abstraction: pluggable backends that
// take an fb.Buffer and push it to the terminal (kitty graphics protocol,
// kitty graphics, sixel, sextant, or half-block cells).
package render

import (
	"io"

	"blitter/internal/fb"
)

// Frame describes one presentable canvas: the pixel buffer plus where it sits
// in the terminal grid (1-based origin) and its footprint in cells.
type Frame struct {
	Buf       *fb.Buffer
	OriginCol int
	OriginRow int
	CellsW    int
	CellsH    int
}

// Backend is a presentation strategy for the framebuffer.
type Backend interface {
	Name() string
	// Init prepares the backend before the first Present.
	Init(w io.Writer) error
	// Invalidate drops internal caches (after resize/clear) so the next
	// Present repaints everything.
	Invalidate()
	// CellsFor reports how many terminal cells a buffer of this size covers.
	CellsFor(bufW, bufH int) (cellsW, cellsH int)
	// Present pushes the buffer to the terminal.
	Present(w io.Writer, f Frame) error
	// Close releases terminal resources (e.g. kitty image cleanup).
	Close(w io.Writer) error
}
