// Package audio provides out-of-band sound for the terminal engine.
// Terminals carry no audio channel, so playback goes through a system
// device (oto) when available and degrades to a silent player otherwise —
// headless machines, SSH sessions, and BLIT_NOSOUND=1 all land on silent.
package audio

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"sync"

	"github.com/ebitengine/oto/v3"
)

// Player plays one-shot synthesized effects. Implementations must be safe
// for concurrent use.
type Player interface {
	// Blip plays a short square-wave blip at the given frequency. No-op when
	// audio is unavailable.
	Blip(freqHz float64)
	Available() bool
	Close()
}

// Silent is the always-available no-op player.
type Silent struct{}

func (Silent) Blip(float64)    {}
func (Silent) Available() bool { return false }
func (Silent) Close()          {}

const (
	sampleRate = 44100
	blipMs     = 70
	volume     = 0.22
)

// Device plays blips through the default system audio device.
type Device struct {
	ctx    *oto.Context
	mu     sync.Mutex
	live   []*oto.Player
	cached map[int][]byte // freqHz -> rendered PCM
}

// Open returns a Device when the system audio stack responds, otherwise a
// Silent player. It never fails.
func Open() Player {
	if os.Getenv("BLIT_NOSOUND") != "" {
		return Silent{}
	}
	op := &oto.NewContextOptions{
		SampleRate:   sampleRate,
		ChannelCount: 1,
		Format:       oto.FormatSignedInt16LE,
	}
	ctx, ready, err := oto.NewContext(op)
	if err != nil {
		return Silent{}
	}
	<-ready
	d := &Device{ctx: ctx, cached: make(map[int][]byte)}
	return d
}

func (d *Device) Available() bool { return d != nil }

// Blip renders (or reuses) a blip at the nearest 10 Hz step and plays it.
func (d *Device) Blip(freqHz float64) {
	if d == nil {
		return
	}
	key := int(freqHz/10) * 10
	if key < 40 {
		key = 40
	}
	if key > 2000 {
		key = 2000
	}

	d.mu.Lock()
	pcm, ok := d.cached[key]
	if !ok {
		pcm = synthBlip(float64(key), blipMs, volume)
		d.cached[key] = pcm
	}
	p := d.ctx.NewPlayer(bytes.NewReader(pcm))
	d.live = append(d.live, p)
	// reap finished players so the slice cannot grow unbounded
	keep := d.live[:0]
	for _, pl := range d.live {
		if pl.IsPlaying() {
			keep = append(keep, pl)
		} else {
			pl.Close()
		}
	}
	d.live = keep
	d.mu.Unlock()
	p.Play()
}

func (d *Device) Close() {
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, p := range d.live {
		p.Close()
	}
	d.live = nil
}

// synthBlip renders a decaying square wave with a downward pitch sweep.
func synthBlip(freqHz float64, ms int, vol float64) []byte {
	n := sampleRate * ms / 1000
	buf := make([]byte, 0, n*2)
	for i := 0; i < n; i++ {
		t := float64(i) / sampleRate
		// sweep: start an octave up, glide down across the blip
		f := freqHz * (1.0 + math.Exp(-t*22))
		sq := 1.0
		if math.Sin(2*math.Pi*f*t) < 0 {
			sq = -1.0
		}
		env := math.Exp(-t * 26)
		v := int16(sq * env * vol * 32767)
		buf = binary.LittleEndian.AppendUint16(buf, uint16(v))
	}
	return buf
}
