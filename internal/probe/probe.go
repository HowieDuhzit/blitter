// Package probe detects terminal graphics capabilities and cell geometry.
package probe

import (
	"bytes"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/term"
)

// Result carries what we learned about the terminal.
type Result struct {
	Backend string // "kitty", "sixel", or "half"

	CellW, CellH     int // cell size in pixels
	ScreenW, ScreenH int // full screen size in pixels
	KittyOK          bool
	SixelOK          bool
}

const (
	defaultBackend = "half"
	defaultCellW   = 10
	defaultCellH   = 20
)

// Sniff returns an env-var-based best guess without touching the TTY.
func Sniff() Result {
	r := Result{
		Backend: defaultBackend,
		CellW:   defaultCellW,
		CellH:   defaultCellH,
	}
	tp := strings.ToLower(os.Getenv("TERM_PROGRAM"))
	t := strings.ToLower(os.Getenv("TERM"))
	kittyCapable :=
		os.Getenv("KITTY_WINDOW_ID") != "" ||
			tp == "kitty" || tp == "ghostty" ||
			strings.Contains(t, "kitty") || strings.Contains(t, "ghostty")
	sixelCapable :=
		strings.Contains(t, "foot") || strings.Contains(t, "konsole") ||
			strings.Contains(t, "xterm") || strings.Contains(t, "wezterm") ||
			tp == "wezterm"
	if kittyCapable {
		r.Backend = "kitty"
		r.KittyOK = true
		r.SixelOK = true // kitty-capable terms are usually also fine; harmless flag
	} else if sixelCapable {
		r.Backend = "sixel"
		r.SixelOK = true
	}
	return r
}

// Query asks the terminal directly over a TTY: screen pixel size (CSI 14t),
// cell pixel size (CSI 16t), and kitty graphics support (APC query).
// Falls back to the sniff result for anything unanswered.
func Query(tty *os.File, timeout time.Duration) Result {
	r := Sniff()

	fd := int(tty.Fd())
	old, err := term.MakeRaw(fd)
	if err != nil {
		return r
	}
	defer term.Restore(fd, old)

	if _, err := tty.WriteString("\x1b[4t\x1b[6t\x1b[c\x1b_Gi=31,s=1,v=1,a=q,t=d,f=24;AAAA\x1b\\"); err != nil {
		return r
	}

	// Deadline-bounded synchronous reads: no goroutine is left blocked on the
	// TTY after we return, so the next owner of stdin (Bubble Tea) sees every
	// keystroke.
	if err := tty.SetReadDeadline(time.Now().Add(timeout)); err != nil {
		return r
	}
	defer tty.SetReadDeadline(time.Time{})

	var buf bytes.Buffer
	tmp := make([]byte, 512)
	for buf.Len() < 4096 {
		n, err := tty.Read(tmp)
		if n > 0 {
			buf.Write(tmp[:n])
		}
		if err != nil || bytes.Contains(buf.Bytes(), []byte("\x1b\\")) {
			break
		}
	}
	return ParseResponses(buf.Bytes(), r)
}

// ParseResponses extracts CSI 14t / 16t replies and the kitty APC ack from
// raw terminal output, merging findings into base.
func ParseResponses(data []byte, base Result) Result {
	r := base
	if h, w, ok := scanCSI(data, "\x1b[4;"); ok {
		r.ScreenW, r.ScreenH = w, h
	}
	if h, w, ok := scanCSI(data, "\x1b[6;"); ok && w > 0 && h > 0 {
		r.CellW, r.CellH = w, h
	}
	if idx := bytes.Index(data, []byte("\x1b_Gi=31;")); idx >= 0 {
		end := bytes.Index(data[idx:], []byte("\x1b\\"))
		if end >= 0 {
			resp := string(data[idx+len("\x1b_Gi=31;") : idx+end])
			if strings.HasPrefix(resp, "OK") {
				r.KittyOK = true
				if r.Backend != "half" {
					r.Backend = "kitty"
				}
			}
		}
	}
	if params, ok := scanDA1(data); ok {
		for _, p := range params {
			if p == "4" {
				r.SixelOK = true
				if !r.KittyOK && r.Backend == "half" {
					r.Backend = "sixel"
				}
			}
		}
	}
	return r
}

// scanDA1 extracts the parameter list from a primary device-attributes reply
// (CSI ? 62 ; 1 ; 4 ; ... c).
func scanDA1(data []byte) ([]string, bool) {
	idx := bytes.Index(data, []byte("\x1b[?"))
	if idx < 0 {
		return nil, false
	}
	rest := string(data[idx+3:])
	end := strings.IndexByte(rest, 'c')
	if end < 0 {
		return nil, false
	}
	return strings.Split(rest[:end], ";"), true
}

func scanCSI(data []byte, prefix string) (h, w int, ok bool) {
	idx := bytes.Index(data, []byte(prefix))
	if idx < 0 {
		return 0, 0, false
	}
	rest := string(data[idx+len(prefix):])
	end := strings.IndexByte(rest, 't')
	if end < 0 {
		return 0, 0, false
	}
	parts := strings.SplitN(rest[:end], ";", 2)
	if len(parts) != 2 {
		return 0, 0, false
	}
	hh, err1 := strconv.Atoi(parts[0])
	ww, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || hh <= 0 || ww <= 0 {
		return 0, 0, false
	}
	return hh, ww, true
}

// Sanitize enforces sane bounds on queried metrics and validates the backend
// claim against actual capability evidence.
func (r Result) Sanitize() Result {
	if r.CellW <= 0 || r.CellW > 512 {
		r.CellW = defaultCellW
	}
	if r.CellH <= 0 || r.CellH > 512 {
		r.CellH = defaultCellH
	}
	switch {
	case r.Backend == "kitty" && !r.KittyOK:
		if r.SixelOK {
			r.Backend = "sixel"
		} else {
			r.Backend = defaultBackend
		}
	case r.Backend == "sixel" && !r.SixelOK:
		r.Backend = defaultBackend
	case r.Backend != "kitty" && r.Backend != "sixel" && r.Backend != "sextant":
		r.Backend = defaultBackend
	}
	return r
}

// PickAuto chooses the best backend from capability evidence:
// kitty > sixel > half.
func PickAuto(r Result) string {
	switch {
	case r.KittyOK:
		return "kitty"
	case r.SixelOK:
		return "sixel"
	default:
		return defaultBackend
	}
}

func (r Result) String() string {
	return fmt.Sprintf("backend=%s cell=%dx%dscreen=%dx%d",
		r.Backend, r.CellW, r.CellH, r.ScreenW, r.ScreenH)
}
