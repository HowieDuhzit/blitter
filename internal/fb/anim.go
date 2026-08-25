package fb

// Anim is a named sequence of sprite frames played at a fixed step cadence.
type Anim struct {
	Frames   []*Sprite
	FrameDur int // sim steps each frame is held
	Loop     bool
}

// Animator plays one Anim at a time, stepped by the fixed-timestep sim.
type Animator struct {
	anims    map[string]*Anim
	current  string
	idx      int
	t        int
	finished bool
}

func NewAnimator() *Animator {
	return &Animator{anims: make(map[string]*Anim)}
}

// Add registers an animation. Empty or nil-frame animations are rejected.
func (a *Animator) Add(name string, frames []*Sprite, frameDur int, loop bool) {
	if name == "" || len(frames) == 0 {
		return
	}
	if frameDur <= 0 {
		frameDur = 1
	}
	a.anims[name] = &Anim{Frames: frames, FrameDur: frameDur, Loop: loop}
}

// Play switches to the named animation, restarting it. Playing an unknown
// name is a no-op that keeps the current frame on screen.
func (a *Animator) Play(name string) {
	anim, ok := a.anims[name]
	if !ok {
		return
	}
	if a.current == name {
		return // resume in place
	}
	a.current = name
	a.idx, a.t, a.finished = 0, 0, false
	_ = anim
}

// Step advances the current animation by one sim step.
func (a *Animator) Step() {
	anim := a.anims[a.current]
	if anim == nil || a.finished && !anim.Loop {
		return
	}
	a.t++
	if a.t < anim.FrameDur {
		return
	}
	a.t = 0
	a.idx++
	if a.idx >= len(anim.Frames) {
		if anim.Loop {
			a.idx = 0
		} else {
			a.idx = len(anim.Frames) - 1
			a.finished = true
		}
	}
}

// Current returns the active frame, or nil when nothing has been played.
func (a *Animator) Current() *Sprite {
	anim := a.anims[a.current]
	if anim == nil {
		return nil
	}
	return anim.Frames[a.idx]
}

// Name reports the active animation ("" before the first Play).
func (a *Animator) Name() string { return a.current }
