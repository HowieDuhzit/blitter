package game

import (
	"bufio"
	"bytes"
	"testing"

	tea "charm.land/bubbletea/v2"

	"blitter/internal/audio"
	"blitter/internal/probe"
	"blitter/internal/render"
)

type fakeAudio struct {
	blips int
	freqs []float64
}

func (f *fakeAudio) Blip(hz float64) { f.blips++; f.freqs = append(f.freqs, hz) }
func (f *fakeAudio) Available() bool { return true }
func (f *fakeAudio) Close()          {}

func newOutputModel(t *testing.T, cols, rows int) (*Model, *fakeAudio, *bytes.Buffer) {
	t.Helper()
	var buf bytes.Buffer
	fa := &fakeAudio{}
	m := New(bufio.NewWriter(&buf), render.NewHalf(),
		probe.Result{Backend: "half", CellW: 10, CellH: 20}, fa)
	m.cols, m.rows = cols, rows
	if !m.relayout() {
		t.Fatal("layout failed")
	}
	m.updateCamera()
	return &m, fa, &buf
}

func TestBounceTriggersBlip(t *testing.T) {
	m, fa, _ := newOutputModel(t, 120, 44)
	for i := 0; i < 300 && fa.blips == 0; i++ {
		steps(m, 1)
	}
	if fa.blips == 0 {
		t.Fatal("ball bouncing must trigger blips")
	}
	for _, hz := range fa.freqs {
		if hz < 180 || hz > 800 {
			t.Fatalf("blip freq %v outside sensible range", hz)
		}
	}
}

func TestPresentWritesChromeAndHUD(t *testing.T) {
	m, _, out := newOutputModel(t, 120, 44)
	m.present()

	s := out.String()
	if !bytes.Contains([]byte(s), []byte("◆ blitter")) {
		t.Fatal("title bar missing")
	}
	if !bytes.Contains([]byte(s), []byte("half-block")) {
		t.Fatal("backend name missing from chrome")
	}
	if !bytes.Contains([]byte(s), []byte("fps")) {
		t.Fatal("fps HUD missing")
	}
	// canvas origin moved below the title row: first cursor write targets row 2+
	if !bytes.Contains([]byte(s), []byte("\x1b[2;")) {
		t.Fatal("canvas should start at row 2 under the title bar")
	}
}

func TestDebugPanelToggles(t *testing.T) {
	m, _, out := newOutputModel(t, 120, 44)
	m.present()
	out.Reset()

	updated, _ := m.Update(tea.KeyPressMsg{Code: 'd'})
	m2 := updated.(Model)
	m2.present()
	s := out.String()
	if !bytes.Contains([]byte(s), []byte("pos ")) || !bytes.Contains([]byte(s), []byte("anim")) {
		t.Fatalf("debug panel content missing: %q", s[len(s)-200:])
	}
	if !bytes.Contains([]byte(s), []byte("╭")) {
		t.Fatal("debug panel should use a rounded lipgloss border")
	}

	// toggle off clears the panel rows
	out.Reset()
	updated, _ = m2.Update(tea.KeyPressMsg{Code: 'd'})
	m3 := updated.(Model)
	m3.present()
	if got := bytes.Count(out.Bytes(), []byte("\x1b[2K")); got < debugLines {
		t.Fatalf("toggle-off must clear %d panel rows, cleared %d", debugLines, got)
	}
}

func TestSilentPlayerIsSafeDefault(t *testing.T) {
	var p audio.Player = audio.Silent{}
	p.Blip(440)
	if p.Available() {
		t.Fatal("silent player must report unavailable")
	}
	p.Close()
}
