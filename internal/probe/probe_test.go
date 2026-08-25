package probe

import "testing"

func TestParseResponsesFull(t *testing.T) {
	data := []byte("\x1b[4;1440;2560t\x1b[6;40;16t\x1b_Gi=31;OK\x1b\\")
	base := Result{Backend: "kitty", CellW: defaultCellW, CellH: defaultCellH}
	r := ParseResponses(data, base)
	if r.CellW != 16 || r.CellH != 40 {
		t.Fatalf("cell metrics wrong: %+v", r)
	}
	if r.ScreenW != 2560 || r.ScreenH != 1440 {
		t.Fatalf("screen metrics wrong: %+v", r)
	}
	if !r.KittyOK {
		t.Fatal("kitty ack not parsed")
	}
}

func TestParseResponsesGarbageFallsBack(t *testing.T) {
	base := Result{Backend: "half", CellW: defaultCellW, CellH: defaultCellH}
	r := ParseResponses([]byte("\x1b[?1;2c"), base)
	if r != base {
		t.Fatalf("garbage must fall back to sniff result: %+v", r)
	}
}

func TestSanitizeRejectsInsaneMetrics(t *testing.T) {
	r := Result{Backend: "kitty", KittyOK: true, CellW: 9999, CellH: -3}.Sanitize()
	if r.CellW != defaultCellW || r.CellH != defaultCellH {
		t.Fatalf("insane metrics must reset to defaults: %+v", r)
	}
	r = Result{Backend: "kitty", CellW: 8, CellH: 16}.Sanitize() // claims kitty, never acked
	if r.Backend != defaultBackend {
		t.Fatalf("unacked kitty claim must downgrade: %+v", r)
	}
}
