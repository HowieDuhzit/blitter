package render

import "fmt"

// DEC private mode 2026: synchronized output. Terminals that support it hold
// the frame until EndSync, preventing tearing mid-update. Unsupported
// terminals ignore both sequences harmlessly.
const (
	syncBegin = "\x1b[?2026h"
	syncEnd   = "\x1b[?2026l"
)

func writeSync(w interface{ Write([]byte) (int, error) }, emit func()) {
	fmt.Fprint(w, syncBegin)
	emit()
	fmt.Fprint(w, syncEnd)
}
