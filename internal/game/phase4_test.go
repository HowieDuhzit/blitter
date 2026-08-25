package game

import (
	"testing"
)

// TestReplayDeterministic is the crown-jewel check: two independent runs
// fed identical input streams must produce identical state-hash sequences.
func TestReplayDeterministic(t *testing.T) {
	script := []struct {
		at   uint64
		keys []string
	}{
		{10, []string{"right+"}},
		{80, []string{"right-", "up+"}},
		{150, []string{"up-", "left+"}},
		{240, []string{"left-", "down+"}},
		{330, []string{"down-"}},
		{400, []string{" "}}, // pause toggle
		{420, []string{" "}}, // unpause
		{450, []string{"r"}}, // respawn
		{500, []string{"s"}}, // scanlines off (must not affect sim)
		{560, []string{"d"}}, // debug toggle (must not affect sim)
		{620, []string{"left+", "up+"}},
		{760, []string{"left-", "up-"}},
	}

	run := func() []uint64 {
		m := NewHeadless(120, 44, "half", 10, 20)
		m.replaying = true
		var evs []RecordedKey
		for _, s := range script {
			for _, k := range s.keys {
				evs = append(evs, RecordedKey{Tick: s.at, Key: k})
			}
		}
		m.inputs = evs
		m.hashes = m.hashes[:0]
		for m.tick < 900 {
			for _, ev := range m.applyDueInputs() {
				m.applyRecorded(ev)
			}
			m.simStep()
			m.hashDue()
		}
		if len(m.hashes) == 0 {
			t.Fatal("no hashes produced")
		}
		return m.hashes
	}

	first := run()
	second := run()
	if len(first) != len(second) {
		t.Fatalf("hash count differs: %d vs %d", len(first), len(second))
	}
	for i := range first {
		if first[i] != second[i] {
			t.Fatalf("divergence at hash #%d: %016x vs %016x", i, first[i], second[i])
		}
	}
}

func TestRecordingRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/rec.json"

	m := NewHeadless(120, 44, "half", 10, 20)
	m.replaying = true
	m.inputs = []RecordedKey{
		{Tick: 5, Key: "right+"},
		{Tick: 50, Key: "right-"},
		{Tick: 60, Key: " "},
	}
	for m.tick < 180 {
		for _, ev := range m.applyDueInputs() {
			m.applyRecorded(ev)
		}
		m.simStep()
		m.hashDue()
	}
	rec := m.Export()
	rec.Cols, rec.Rows, rec.Backend = 120, 44, "half"
	if err := SaveRecording(path, rec); err != nil {
		t.Fatal(err)
	}

	loaded, err := LoadRecording(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := RunHeadlessReplay(loaded); err != nil {
		t.Fatalf("recorded session must replay cleanly: %v", err)
	}
}

func TestHeldKeysApplyContinuousThrust(t *testing.T) {
	m := NewHeadless(120, 44, "half", 10, 20)
	vx0 := m.vx

	m.held[3] = true // right
	steps(m, 30)
	if m.vx <= vx0 {
		t.Fatalf("held right must accelerate: %v -> %v", vx0, m.vx)
	}

	m.held[3] = false
	vx := m.vx
	steps(m, 30)
	if m.vx >= vx {
		t.Fatal("released key must stop thrust (damping only)")
	}
}

func TestScanlinesDarkenOddRows(t *testing.T) {
	m := newTestModel(t, 120, 44)
	m.compose()

	even := m.buf.Pix[10*m.buf.W+60] // row 10 (even)
	odd := m.buf.Pix[11*m.buf.W+60]  // row 11 (odd, scanline-darkened)
	// sky gradient means rows differ naturally; scanline row must be
	// strictly darker than the same gradient position would predict —
	// compare against the row two above (same parity, similar gradient)
	ref := m.buf.Pix[9*m.buf.W+60]
	if odd.R >= even.R && even.R >= ref.R {
		// gradient increases downward; odd row should break the monotonic run
		t.Fatalf("scanline darkening not visible: ref=%v even=%v odd=%v", ref, even, odd)
	}
}

func TestImpactFlashAndShakeTrigger(t *testing.T) {
	m := NewHeadless(120, 44, "half", 10, 20)
	// slam the ball downward hard
	m.vy = maxSpeed
	steps(m, 1)
	if m.flash == 0 && m.shake == 0 {
		// may need a few steps to hit terrain
		hit := false
		for i := 0; i < 120; i++ {
			m.vy = maxSpeed
			steps(m, 1)
			if m.flash > 0 || m.shake > 0 {
				hit = true
				break
			}
		}
		if !hit {
			t.Fatal("hard impact must trigger flash/shake")
		}
	}
	if m.flash > 5 || m.shake > 6 {
		t.Fatalf("effect durations out of bounds: flash=%d shake=%d", m.flash, m.shake)
	}
	// settle the ball so nothing refills the effects, then verify decay
	m.vx, m.vy = 0, 0
	steps(m, 30)
	if m.flash != 0 || m.shake != 0 {
		t.Fatalf("effects must decay: flash=%d shake=%d", m.flash, m.shake)
	}
}
