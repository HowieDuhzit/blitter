// Command blit runs the Blitter terminal pixel game-engine demo.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	tea "charm.land/bubbletea/v2"
	"golang.org/x/term"

	"blitter/internal/audio"
	"blitter/internal/dbg"
	"blitter/internal/game"
	"blitter/internal/probe"
	"blitter/internal/render"
)

func main() {
	os.Exit(run())
}

func run() int {
	backendFlag := flag.String("backend", "auto", "renderer: auto | kitty | sixel | sextant | half")
	recordFlag := flag.String("record", "", "record inputs+state hashes to a JSON file")
	replayFlag := flag.String("replay", "", "headlessly replay a recording and verify hashes")
	flag.Parse()

	switch *backendFlag {
	case "auto", "kitty", "sixel", "sextant", "half":
	default:
		fmt.Fprintf(os.Stderr, "blit: unknown backend %q (want auto, kitty, sixel, sextant, or half)\n", *backendFlag)
		return 2
	}

	if *recordFlag != "" && *replayFlag != "" {
		fmt.Fprintln(os.Stderr, "blit: -record and -replay are mutually exclusive")
		return 2
	}

	if *replayFlag != "" {
		rec, err := game.LoadRecording(*replayFlag)
		if err != nil {
			fmt.Fprintf(os.Stderr, "replay: %v\n", err)
			return 1
		}
		if err := game.RunHeadlessReplay(rec); err != nil {
			fmt.Fprintf(os.Stderr, "REPLAY FAILED: %v\n", err)
			return 1
		}
		fmt.Printf("replay verified: %d inputs, %d state hashes all match\n",
			len(rec.Inputs), len(rec.Hashes))
		return 0
	}

	start := time.Now()
	metrics := probe.Sniff()
	if *backendFlag != "half" {
		if q := probe.Query(os.Stdin, 350*time.Millisecond); q.KittyOK || q.SixelOK ||
			q.CellW != metrics.CellW {
			metrics = q
		}
	}
	switch *backendFlag {
	case "auto":
		metrics.Backend = probe.PickAuto(metrics)
	case "kitty":
		metrics.KittyOK = true // explicit request; Sanitize still guards on ack
		metrics.Backend = "kitty"
	case "sixel":
		metrics.SixelOK = true
		metrics.Backend = "sixel"
	case "sextant":
		metrics.Backend = "sextant"
	case "half":
		metrics.Backend = "half"
	}
	metrics = metrics.Sanitize()

	var backend render.Backend
	switch metrics.Backend {
	case "kitty":
		backend = render.NewKitty(metrics.CellW, metrics.CellH)
	case "sixel":
		backend = render.NewSixel(metrics.CellW, metrics.CellH)
	case "sextant":
		backend = render.NewSextant()
	default:
		backend = render.NewHalf()
	}

	out := bufio.NewWriterSize(os.Stdout, 1<<20)

	dbg.Init(os.Getenv("BLIT_DEBUG"))
	defer terminalSession(os.Stdout, backend)()

	// WithoutRenderer means Bubble Tea performs NO terminal setup
	// (initTerminal returns early) — including raw mode. We own the
	// terminal, so we enable raw input ourselves and restore on exit.
	stdinFd := int(os.Stdin.Fd())
	var oldState *term.State
	if term.IsTerminal(stdinFd) {
		if st, err := term.MakeRaw(stdinFd); err == nil {
			oldState = st
			defer term.Restore(stdinFd, oldState)
		}
	}

	snd := audio.Open()
	defer snd.Close()
	m := game.New(out, backend, metrics, snd)
	if *recordFlag != "" {
		game.StartRecording(&m)
	}
	opts := []tea.ProgramOption{tea.WithoutRenderer()}
	if path := os.Getenv("BLIT_DEBUG"); path != "" {
		dbg.Log("pre-run backend=%s metrics=%+v", backend.Name(), metrics)
		opts = append(opts, tea.WithFilter(func(_ tea.Model, msg tea.Msg) tea.Msg {
			dbg.Log("msg %T", msg)
			return msg
		}))
	}
	p := tea.NewProgram(m, opts...)
	final, err := p.Run()
	dbg.Log("post-run err=%v", err)
	if *recordFlag != "" {
		if fm, ok := final.(game.Model); ok {
			rec := fm.Export()
			if serr := game.SaveRecording(*recordFlag, rec); serr != nil {
				fmt.Fprintf(os.Stderr, "record: %v\n", serr)
				return 1
			}
			fmt.Printf("recorded %d inputs, %d state hashes -> %s\n",
				len(rec.Inputs), len(rec.Hashes), *recordFlag)
		}
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "blit: %v\n", err)
		return 1
	}
	fmt.Printf("session ended · backend=%s · probed %v\n", metrics.Backend, time.Since(start).Round(time.Second))
	return 0
}

func terminalSession(w io.Writer, backend render.Backend) func() {
	fmt.Fprint(w, "\x1b[?1049h\x1b[?25l\x1b[2J")
	return func() {
		_ = backend.Close(w)
		fmt.Fprint(w, "\x1b[0m\x1b[?25h\x1b[?1049l")
	}
}
