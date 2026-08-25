# Blitter

A SNES-style pixel game engine that renders inside the terminal. Named for
the sprite-compositing chips that made 16-bit consoles possible — and for
Bell Labs' *Blit* graphical terminal, its spiritual ancestor.

Phase 0 proved the loop. Phases 1–4 made it an engine: layered parallax
scenes, a scrolling tilemap world, four presentation backends, chiptune
audio, screen effects, and deterministic replay.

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

### Backends

| Backend | Fidelity | Throughput | Works on |
|---|---|---|---|
| `kitty` | Real pixels, paletted PNG/frame, image-ID replacement | Best; -47% bytes vs RGBA | Ghostty, kitty, WezTerm, Konsole |
| `sixel` | Real pixels, ≤256-color quantized bands, RLE, palette cache | Heavy: full re-encode each frame | WezTerm, foot, Konsole, xterm |
| `sextant` | 2x3 sub-pixels/cell — 3x half-block resolution | Cell-diffed | Unicode-13 fonts (newer terminals) |
| `half-block` | 2 vertical px/cell, truecolor, dirty-cell diff | Lightest | Any Unicode+truecolor terminal |

All backends wrap presents in DEC Mode 2026 synchronized output (tear-free
where supported, ignored elsewhere).

Auto-detection probes kitty graphics (APC ack), sixel (DA1 capability `4`),
and cell metrics (CSI 14t/16t); falls back to env sniffing, then half-block.
Zero-size terminals (odd ptys/multiplexers) get an explicit TIOCGWINSZ retry.

## Run

```sh
go build -o blit ./cmd/blit
./blit                          # auto backend
./blit -backend kitty           # force kitty graphics
./blit -backend sextant         # 3x resolution mode
./blit -backend half            # universal fallback
```

Keys: `q`/`esc` quit · `space` pause · `r` reset · `d` debug panel ·
`s` scanlines · arrows drift the player (held-key state, release-aware).

## Deterministic replay

```sh
./blit -record session.json     # play, then quit; writes inputs + hashes
./blit -replay session.json     # headless verification: exit 0 = identical
```

The simulation is fully deterministic: no wall clock, no unseeded randomness,
input held-state driven by press/release events pinned to sim ticks. Replay
runs without a terminal and compares a rolling FNV-1a hash of sim state every
60 ticks; any divergence names the exact tick.

## Audio

Terminals carry no audio channel. `internal/audio` synthesizes chiptune
blips (decaying square wave, pitch swept by impact speed) and plays them
out-of-band through oto. No device (headless, SSH) or `BLIT_NOSOUND=1`
degrades to a silent player — the game never blocks on audio.

## Layout

- `internal/fb` — framebuffer, sprites, blitting, damage tracking, layers,
  tilemaps, animator
- `internal/render` — Backend interface + kitty / sixel / sextant / half
  presenters, Mode 2026 sync helper
- `internal/probe` — capability + cell-metrics detection, backend selection
- `internal/game` — loop, world generation, physics/collision, camera,
  effects, replay, HUD
- `internal/audio` — synth blips, oto device, silent fallback
- `internal/assets` — PNG+JSON spritesheet loader
- `cmd/blit` — demo binary

## Environment

- `BLIT_DEBUG=path` — append-only message/sim trace
- `BLIT_NOSOUND=1` — force silent audio
- `BLIT_SNAPDIR=dir` — dump composed frames as PNGs (tests)

## Roadmap

- [x] Phase 0: framebuffer, kitty + half-block presenters, 60 Hz loop, demo
- [x] Phase 1: scene layers + parallax, tilemap + camera + collision, sixel
- [x] Phase 2: animator state machine, rolling player animation, PNG+JSON
      spritesheet pipeline, spec-correct sixel `$`-sections
- [x] Phase 3: audio bridge, lipgloss chrome, sixel palette cache, kitty
      paletted-PNG path (-47% frame bytes)
- [x] Phase 4: sextant density backend, screen effects, deterministic replay
- [ ] Future: netplay via input-sync (replay is the base), palette-quantized
      animation for sixel cache, real game content

## Notes

- Key-release events require a kitty-keyboard-protocol terminal; the HUD
  shows whether release events are live (`++rel`).
- tmux/zellij mangle image protocols unless passthrough is enabled; use the
  half backend there.
- Windows Terminal supports neither kitty nor sixel: half-block or sextant.
- Sixel has no cell-based placement, so on-screen size varies by terminal.
