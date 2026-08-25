package game

import (
	"bufio"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"image/color"
	"io"
	"math"
	"os"

	"blitter/internal/audio"
	"blitter/internal/probe"
	"blitter/internal/render"
)

// RecordedKey is one key press pinned to the sim tick it landed on.
type RecordedKey struct {
	Tick uint64 `json:"tick"`
	Key  string `json:"key"`
}

// Recording captures everything needed to replay a session deterministically:
// the terminal geometry and backend the world was laid out at, every input
// event with its tick, and a rolling FNV-1a hash of simulation state.
type Recording struct {
	Cols    int           `json:"cols"`
	Rows    int           `json:"rows"`
	Backend string        `json:"backend"`
	CellW   int           `json:"cell_w"`
	CellH   int           `json:"cell_h"`
	Inputs  []RecordedKey `json:"inputs"`
	Hashes  []uint64      `json:"hashes"`
}

const hashEvery = 60 // sim ticks between state hashes

// stateHash folds the simulation state into a 64-bit FNV-1a digest. Floats
// go in as exact bit patterns; nothing wall-clock-dependent may leak in.
func (m *Model) stateHash() uint64 {
	h := fnv.New64a()
	var buf [8]byte
	putU64 := func(v uint64) {
		for i := 0; i < 8; i++ {
			buf[i] = byte(v >> (i * 8))
		}
		h.Write(buf[:])
	}
	putU64(math.Float64bits(m.x))
	putU64(math.Float64bits(m.y))
	putU64(math.Float64bits(m.vx))
	putU64(math.Float64bits(m.vy))
	putU64(uint64(m.camX))
	putU64(uint64(m.camY))
	putU64(m.tick)
	if spr := m.anim.Current(); spr != nil {
		putU64(packColor(spr.Pix[0])) // frame identity via first pixel
	}
	return h.Sum64()
}

// recordKey logs a key press when recording is active.
func (m *Model) recordKey(key string) {
	if m.recording {
		m.inputs = append(m.inputs, RecordedKey{Tick: m.tick, Key: key})
	}
}

// applyDueInputs feeds replay inputs whose tick has arrived. Returns the
// keys applied this tick.
func (m *Model) applyDueInputs() []string {
	if !m.replaying || m.replayIdx >= len(m.inputs) {
		return nil
	}
	var applied []string
	for m.replayIdx < len(m.inputs) && m.inputs[m.replayIdx].Tick <= m.tick {
		applied = append(applied, m.inputs[m.replayIdx].Key)
		m.replayIdx++
	}
	return applied
}

// hashDue appends a state hash when the tick boundary calls for one.
func (m *Model) hashDue() {
	if m.tick%hashEvery == 0 {
		m.hashes = append(m.hashes, m.stateHash())
	}
}

func saveRecording(path string, r *Recording) error {
	raw, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o644)
}

func loadRecording(path string) (*Recording, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var r Recording
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// StartRecording enables input recording on a live model.
func StartRecording(m *Model) { m.recording = true }

// Export snapshots the recording for persistence.
func (m *Model) Export() *Recording {
	return &Recording{
		Cols:    m.cols,
		Rows:    m.rows,
		Backend: m.metrics.Backend,
		CellW:   m.metrics.CellW,
		CellH:   m.metrics.CellH,
		Inputs:  m.inputs,
		Hashes:  m.hashes,
	}
}

// NewHeadless builds a model for terminal-free simulation, reconstructing
// the layout a recorded session used.
func NewHeadless(cols, rows int, backend string, cellW, cellH int) *Model {
	metrics := probe.Result{Backend: backend, CellW: cellW, CellH: cellH}
	var be render.Backend
	switch backend {
	case "kitty":
		be = render.NewKitty(cellW, cellH)
	case "sixel":
		be = render.NewSixel(cellW, cellH)
	case "sextant":
		be = render.NewSextant()
	default:
		be = render.NewHalf()
	}
	m := New(bufio.NewWriter(io.Discard), be, metrics, audio.Silent{})
	m.cols, m.rows = cols, rows
	m.relayout()
	m.updateCamera()
	return &m
}

func packColor(c color.RGBA) uint64 {
	return uint64(c.R)<<16 | uint64(c.G)<<8 | uint64(c.B)
}

// applyRecorded applies one recorded input event: "up+"/"up-" toggle held
// state; anything else is a discrete press.
func (m *Model) applyRecorded(ev string) {
	if len(ev) > 1 {
		switch ev[len(ev)-1] {
		case '+', '-':
			idx, ok := arrowIndex[ev[:len(ev)-1]]
			if ok {
				m.held[idx] = ev[len(ev)-1] == '+'
			}
			return
		}
	}
	m.pressKey(ev)
}

// RunHeadlessReplay replays a recording without a terminal and verifies the
// state hashes match. Returns an error describing the first divergence.
func RunHeadlessReplay(rec *Recording) error {
	m := NewHeadless(rec.Cols, rec.Rows, rec.Backend, rec.CellW, rec.CellH)
	if !m.relayout() {
		return fmt.Errorf("headless layout failed at %dx%d", rec.Cols, rec.Rows)
	}
	m.replaying = true
	m.inputs = rec.Inputs
	m.hashes = m.hashes[:0]

	maxTick := m.tick
	if n := len(rec.Inputs); n > 0 {
		if last := rec.Inputs[n-1].Tick; last > maxTick {
			maxTick = last
		}
	}
	if want := uint64(len(rec.Hashes)) * hashEvery; want > maxTick {
		maxTick = want
	}

	for m.tick < maxTick {
		for _, ev := range m.applyDueInputs() {
			m.applyRecorded(ev)
		}
		m.simStep()
		m.hashDue()
	}

	if len(m.hashes) != len(rec.Hashes) {
		return fmt.Errorf("hash count mismatch: replayed %d, recorded %d",
			len(m.hashes), len(rec.Hashes))
	}
	for i := range rec.Hashes {
		if m.hashes[i] != rec.Hashes[i] {
			return fmt.Errorf("divergence at hash #%d (tick %d): replayed %016x, recorded %016x",
				i, (i+1)*hashEvery, m.hashes[i], rec.Hashes[i])
		}
	}
	return nil
}

// SaveRecording persists a recording snapshot to path.
func SaveRecording(path string, r *Recording) error { return saveRecording(path, r) }

// LoadRecording reads a recording from path.
func LoadRecording(path string) (*Recording, error) { return loadRecording(path) }
