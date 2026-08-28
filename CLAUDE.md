# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What this is

Blitter is a SNES-style pixel game engine that renders inside a terminal, using
Bubble Tea v2 purely as an event pump (`tea.WithoutRenderer()`) — this repo owns
raw mode, the alt-screen, and all presentation. Named for sprite-compositing
chips and Bell Labs' *Blit* terminal.

## Commands

```sh
go build -o blit ./cmd/blit       # build the demo binary
./blit                             # auto-detect backend
./blit -backend kitty|sixel|sextant|half
go test ./...                      # run all tests
go test ./internal/render/... -run TestName -v   # single test
go vet ./...
```

Deterministic replay (used for regression-checking simulation changes):

```sh
./blit -record session.json        # play, then quit; writes inputs + hashes
./blit -replay session.json        # headless verification; exit 0 = identical
```

Env vars:
- `BLIT_DEBUG=path` — append-only message/sim trace log (see `internal/dbg`)
- `BLIT_NOSOUND=1` — force silent audio (also auto-degrades headless/no-device)
- `BLIT_SNAPDIR=dir` — tests dump composed frames as PNGs here for visual inspection

## Architecture

```
game code ──> engine core ──> render.Backend ──> terminal
              │ fixed-timestep sim (60 Hz, accumulator, deterministic)
              │ fb.Scene: z-ordered layers with per-layer parallax
              │ fb.Tilemap: visible-range tile drawing, solidity queries
              │ fb.Animator: state-machine sprite animation
              │ input: held-key state from press/release (kitty protocol)
              └─ Bubble Tea v2 = event pump only (WithoutRenderer;
                  we own raw mode, alt-screen, and presentation)
```

Package layout:
- `internal/fb` — framebuffer, sprites, blitting, damage tracking, layers, tilemaps, animator
- `internal/render` — `Backend` interface + kitty / sixel / sextant / half presenters, Mode 2026 sync helper
- `internal/probe` — terminal capability + cell-metrics detection, backend auto-selection
- `internal/game` — the `tea.Model`: fixed-timestep loop, procedural world generation, physics/collision, camera, screen effects, replay recording, HUD
- `internal/audio` — chiptune blip synth, oto device, silent fallback
- `internal/assets` — PNG+JSON spritesheet loader
- `internal/dbg` — tiny append-only debug logger shared across packages, gated by `BLIT_DEBUG`
- `cmd/blit` — the demo binary (flag parsing, backend selection, terminal session lifecycle)

### Determinism is load-bearing

`internal/game`'s simulation must never read the wall clock or unseeded
randomness inside `simStep`. Fixed 60 Hz step, held-key state driven by
press/release events pinned to sim ticks, and even camera-shake jitter is
derived from `m.tick` (not time). This is what makes `-record`/`-replay`
work: replay compares a rolling FNV-1a hash of sim state every 60 ticks and
names the exact divergent tick on mismatch. When touching `game.go` or
`replay.go`, preserve this property — anything that introduces wall-clock
or nondeterministic input into the sim step will silently break replay
verification rather than fail loudly.

### Render backends

Four interchangeable implementations of `render.Backend` (`internal/render`),
picked by `internal/probe` capability detection (kitty APC ack, sixel DA1
capability `4`, cell metrics via CSI 14t/16t) or forced via `-backend`:

| Backend | Fidelity | Notes |
|---|---|---|
| `kitty` | Real pixels | Paletted PNG/frame, image-ID replacement |
| `sixel` | Real pixels, ≤256-color | Full re-encode each frame |
| `sextant` | 2x3 sub-pixels/cell | 3x half-block resolution, cell-diffed |
| `half-block` | 2 vertical px/cell | Truecolor, dirty-cell diff, universal fallback |

All backends wrap presents in DEC Mode 2026 synchronized output
(`internal/render/sync.go`). Zero-size terminals (odd ptys/multiplexers) get
an explicit TIOCGWINSZ retry in `game.go`'s tick handler.

### Testing conventions

- `render_test.go`/`phase*_test.go` files are snapshot-style: they compose
  frames and can dump PNGs via `BLIT_SNAPDIR` for manual inspection rather
  than pixel-diffing against golden files.
- `roundtrip_test.go` in `internal/render` verifies encode/decode symmetry
  for the pixel-protocol backends.
