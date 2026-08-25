// Package game wires the engine core into a Bubble Tea v2 program:
// fixed-timestep simulation, layered scene composition, scrolling tilemap
// world with camera follow, direct-to-terminal presentation through a
// render.Backend, and action-style input.
package game

import (
	"bufio"
	"fmt"
	"image/color"
	"math"
	"math/rand"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"golang.org/x/term"

	"charm.land/lipgloss/v2"

	"blitter/internal/audio"
	"blitter/internal/dbg"
	"blitter/internal/fb"
	"blitter/internal/probe"
	"blitter/internal/render"
)

const (
	topRows       = 1 // title bar
	hudRows       = 1 // status line under the canvas
	targetAspectW = 256.0
	targetAspectH = 224.0
	maxStepsPerTx = 6

	tileSize     = 16
	worldTilesW  = 56 // 896 px
	worldTilesH  = 20 // 320 px
	playerSize   = 14
	maxSpeed     = 240.0
	accel        = 520.0
	layerBufWide = 1280
	debugLines   = 6
)

var (
	skyTop          = color.RGBA{R: 16, G: 24, B: 52, A: 255}
	skyBottom       = color.RGBA{R: 43, G: 58, B: 103, A: 255}
	borderColor     = color.RGBA{R: 42, G: 47, B: 58, A: 255}
	hudAccent       = lipgloss.NewStyle().Foreground(lipgloss.Color("#7aa2f7")).Bold(true)
	hudDim          = lipgloss.NewStyle().Foreground(lipgloss.Color("#565f89"))
	hudGood         = lipgloss.NewStyle().Foreground(lipgloss.Color("#9ece6a"))
	hudWarn         = lipgloss.NewStyle().Foreground(lipgloss.Color("#f7768e"))
	debugPanelStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("#565f89")).
			Padding(0, 1)
)

type tickMsg time.Time

func tickAfter(d time.Duration) tea.Cmd {
	return tea.Tick(d, func(t time.Time) tea.Msg { return tickMsg(t) })
}

type Model struct {
	out     *bufio.Writer
	backend render.Backend
	metrics probe.Result

	laidOut bool
	cols    int
	rows    int
	layout  render.Frame
	buf     *fb.Buffer
	ball    *fb.Sprite
	anim    *fb.Animator
	audio   audio.Player
	blips   int

	set    *fb.TileSet
	tm     *fb.Tilemap
	scene  *fb.Scene
	camX   int
	camY   int
	worldW int
	worldH int

	x, y   float64
	vx, vy float64
	paused bool

	enhOK      bool
	releaseOK  bool
	debug      bool
	debugDrawn int
	scanlines  bool
	flash      int // frames of white flash remaining
	shake      int // frames of camera shake remaining
	tick       uint64

	recording bool
	replaying bool
	inputs    []RecordedKey
	hashes    []uint64
	replayIdx int
	held      [4]bool // up, down, left, right — press/release tracked state

	frameDur time.Duration
	step     time.Duration
	last     time.Time
	acc      time.Duration

	winStart   time.Time
	presentCnt int
	simCnt     int
	fpsRender  float64
	fpsSim     float64
}

func New(out *bufio.Writer, backend render.Backend, metrics probe.Result, snd audio.Player) Model {
	m := Model{
		out:       out,
		backend:   backend,
		metrics:   metrics,
		ball:      makeBall(playerSize),
		audio:     snd,
		frameDur:  time.Second / 60,
		step:      time.Second / 60,
		vx:        60,
		vy:        -45,
		scanlines: true,
	}
	m.anim = fb.NewAnimator()
	m.anim.Add("roll-right", makeBallFrames(playerSize, 8, +1), 5, true)
	m.anim.Add("roll-left", makeBallFrames(playerSize, 8, -1), 5, true)
	m.anim.Play("roll-right")
	m.buildWorld()
	return m
}

// buildWorld generates the procedural level: tileset, terrain tilemap,
// and the parallax scene (clouds, distant hills).
func (m *Model) buildWorld() {
	rng := rand.New(rand.NewSource(7))

	m.set = fb.NewTileSet(tileSize)
	grassID := m.set.Add(makeGrassTile(rng), true)
	flowerID := m.set.Add(makeFlowerTile(rng), true)
	dirtID := m.set.Add(makeDirtTile(rng), true)
	stoneID := m.set.Add(makeStoneTile(rng), true)

	m.worldW = worldTilesW * tileSize
	m.worldH = worldTilesH * tileSize
	m.tm = fb.NewTileMap(worldTilesW, worldTilesH, m.set)

	for tx := 0; tx < worldTilesW; tx++ {
		h := terrainHeight(tx)
		for ty := 0; ty < worldTilesH; ty++ {
			switch {
			case ty < h:
				// air
			case ty == h:
				if rng.Intn(8) == 0 {
					m.tm.SetAt(tx, ty, flowerID)
				} else {
					m.tm.SetAt(tx, ty, grassID)
				}
			case ty <= h+3:
				m.tm.SetAt(tx, ty, dirtID)
			default:
				m.tm.SetAt(tx, ty, stoneID)
			}
		}
	}

	m.scene = fb.NewScene()
	m.scene.Add(buildCloudsLayer(rng))
	m.scene.Add(buildHillsLayer())
}

func terrainHeight(tx int) int {
	h := 9 + int(2.6*math.Sin(float64(tx)*0.31)+2.1*math.Sin(float64(tx)*0.117+1.4))
	return min(max(h, 4), worldTilesH-4)
}

func buildCloudsLayer(rng *rand.Rand) *fb.Layer {
	const hgt = 96
	l := fb.NewLayer(layerBufWide, hgt, 0.25)
	for i := 0; i < 9; i++ {
		cx, cy := rng.Intn(layerBufWide-90), 6+rng.Intn(44)
		w, hh := 26+rng.Intn(34), 8+rng.Intn(9)
		for y := -hh; y <= hh; y++ {
			for x := -w; x <= w; x++ {
				d := float64(x*x)/(float64(w)*float64(w)) +
					float64(y*y)/(float64(hh)*float64(hh))
				if d > 1 {
					continue
				}
				c := color.RGBA{R: 214, G: 224, B: 245, A: 255}
				if d < 0.55 {
					c = color.RGBA{R: 240, G: 245, B: 255, A: 255}
				}
				l.Buf.Set(cx+x, cy+y, c)
			}
		}
	}
	return l
}

func buildHillsLayer() *fb.Layer {
	const hgt = 130
	l := fb.NewLayer(layerBufWide, hgt, 0.5)
	for x := 0; x < layerBufWide; x++ {
		top := 42 + int(19*math.Sin(float64(x)*0.011)+
			10*math.Sin(float64(x)*0.027+2.1)+
			5*math.Sin(float64(x)*0.053+0.7))
		for y := max(top, 0); y < hgt; y++ {
			depth := y - top
			shade := uint8(min(38+depth*2, 92))
			l.Buf.Set(x, y, color.RGBA{R: shade / 2, G: shade, B: shade * 3 / 4, A: 255})
		}
	}
	return l
}

func (m Model) Init() tea.Cmd {
	m.last = time.Now()
	m.winStart = m.last
	return tickAfter(m.frameDur)
}

func (m Model) View() tea.View {
	v := tea.NewView("")
	v.KeyboardEnhancements.ReportEventTypes = true
	return v
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tickMsg:
		if !m.laidOut && m.cols == 0 {
			// Some environments (odd ptys, multiplexers) never deliver a
			// usable WindowSizeMsg. Ask the TTY directly, once per tick.
			if w, h, err := term.GetSize(int(os.Stdout.Fd())); err == nil && w > 0 && h > 0 {
				m.cols, m.rows = w, h
				m.laidOut = m.relayout()
				if m.laidOut {
					fmt.Fprint(m.out, "\x1b[2J")
					m.backend.Invalidate()
				}
			}
		}
		now := time.Time(msg)
		dt := now.Sub(m.last)
		m.last = now
		if dt > 250*time.Millisecond || dt <= 0 {
			dt = m.frameDur
		}
		m.acc += dt
		steps := 0
		for m.acc >= m.step && steps < maxStepsPerTx {
			if !m.paused && m.laidOut {
				m.simStep()
				m.hashDue()
			}
			m.acc -= m.step
			steps++
			m.simCnt++
		}
		if m.laidOut {
			m.present()
		}
		m.bookkeep(now)
		return m, tickAfter(m.frameDur)

	case tea.WindowSizeMsg:
		m.cols, m.rows = msg.Width, msg.Height
		m.laidOut = m.relayout()
		fmt.Fprint(m.out, "\x1b[2J")
		m.backend.Invalidate()
		return m, nil

	case tea.KeyboardEnhancementsMsg:
		m.enhOK = msg.SupportsKeyDisambiguation()
		m.releaseOK = msg.SupportsEventTypes()
		return m, nil

	case tea.KeyPressMsg:
		key := msg.String()
		switch key {
		case "up", "down", "left", "right":
			idx := arrowIndex[key]
			if !msg.IsRepeat && !m.held[idx] {
				m.held[idx] = true
				m.recordKey(key + "+")
			}
		default:
			if !msg.IsRepeat {
				m.recordKey(key)
				if m.pressKey(key) {
					return m, tea.Quit
				}
			}
		}
		return m, nil

	case tea.KeyReleaseMsg:
		idx, ok := arrowIndex[msg.String()]
		if ok && m.held[idx] {
			m.held[idx] = false
			m.recordKey(msg.String() + "-")
		}
		return m, nil
	}
	return m, nil
}

var arrowIndex = map[string]int{"up": 0, "down": 1, "left": 2, "right": 3}

// pressKey handles one discrete key action; returns true to quit.
func (m *Model) pressKey(key string) bool {
	switch key {
	case "q", "esc", "ctrl+c":
		return true
	case " ":
		m.paused = !m.paused
	case "r":
		spawnTx := worldTilesW / 2
		m.x = float64(spawnTx*tileSize) - float64(m.ball.W)/2
		m.y = float64((terrainHeight(spawnTx) - 3) * tileSize)
		m.vx, m.vy = 60, -45
	case "d":
		m.debug = !m.debug
	case "s":
		m.scanlines = !m.scanlines
	}
	return false
}

func clampV(v float64) float64 {
	if v > maxSpeed {
		return maxSpeed
	}
	if v < -maxSpeed {
		return -maxSpeed
	}
	return v
}

func (m *Model) simStep() {
	m.tick++
	if m.flash > 0 {
		m.flash--
	}
	if m.shake > 0 {
		m.shake--
	}
	dt := m.step.Seconds()

	// Defensive: if the ball ever ends up embedded (spawn edge cases,
	// future tile edits), walk it upward until free.
	if m.collides(m.x, m.y) {
		for i := 0; i < tileSize*3 && m.collides(m.x, m.y); i++ {
			m.y--
		}
		m.vy = -math.Abs(m.vy)
	}

	// gentle drift damping so the world doesn't turn into a pinball machine
	damp := math.Pow(0.72, dt)
	m.vx *= damp
	m.vy *= damp

	thrust := accel * dt
	if m.held[0] {
		m.vy = clampV(m.vy - thrust)
	}
	if m.held[1] {
		m.vy = clampV(m.vy + thrust)
	}
	if m.held[2] {
		m.vx = clampV(m.vx - thrust)
	}
	if m.held[3] {
		m.vx = clampV(m.vx + thrust)
	}

	m.moveAxis(m.vx*dt, 0)
	m.moveAxis(0, m.vy*dt)
	m.updateCamera()

	// roll animation follows horizontal travel direction
	if m.vx > 4 && m.anim.Name() != "roll-right" {
		m.anim.Play("roll-right")
	} else if m.vx < -4 && m.anim.Name() != "roll-left" {
		m.anim.Play("roll-left")
	}
	m.anim.Step()
}

func (m *Model) collides(x, y float64) bool {
	w, h := float64(m.ball.W), float64(m.ball.H)
	pts := [][2]float64{
		{x, y}, {x + w/2, y}, {x + w - 1, y},
		{x, y + h/2}, {x + w - 1, y + h/2},
		{x, y + h - 1}, {x + w/2, y + h - 1}, {x + w - 1, y + h - 1},
	}
	for _, p := range pts {
		if m.tm.SolidAt(int(p[0]), int(p[1])) {
			return true
		}
	}
	return false
}

func (m *Model) moveAxis(dx, dy float64) {
	nx, ny := m.x+dx, m.y+dy
	if dx != 0 {
		if m.collides(nx, m.y) {
			m.vx = -m.vx * 0.6
			m.bounce()
		} else {
			m.x = nx
		}
	}
	if dy != 0 {
		if m.collides(m.x, ny) {
			m.vy = -m.vy * 0.6
			m.bounce()
		} else {
			m.y = ny
		}
	}
}

// bounce plays a blip pitched by impact speed and fires screen effects on
// hard impacts.
func (m *Model) bounce() {
	impact := math.Max(math.Abs(m.vx), math.Abs(m.vy))
	m.audio.Blip(180 + impact*2.2)
	m.blips++
	if impact > 140 {
		m.flash = 5
		m.shake = 6
	}
}

func (m *Model) updateCamera() {
	maxCamX := max(m.worldW-m.buf.W, 0)
	maxCamY := max(m.worldH-m.buf.H, 0)
	camX := min(max(int(m.x)-m.buf.W/2, 0), maxCamX)
	camY := min(max(int(m.y)-m.buf.H/2, 0), maxCamY)

	// impact shake: deterministic jitter off the sim tick (never wall clock,
	// so replay stays exact)
	if m.shake > 0 {
		jx := int((m.tick % 5)) - 2
		jy := int((m.tick % 3)) - 1
		camX = min(max(camX+jx, 0), maxCamX)
		camY = min(max(camY+jy, 0), maxCamY)
	}
	m.camX, m.camY = camX, camY
}

// relayout computes canvas geometry from the current terminal size. Returns
// false when the terminal is too small to lay out (buffer left untouched).
func (m *Model) relayout() bool {
	gameDebug("relayout cols=%d rows=%d", m.cols, m.rows)
	if m.cols < 16 || m.rows < 5 {
		return false
	}
	availRows := m.rows - topRows - hudRows
	var w, h int
	if m.metrics.Backend == "kitty" || m.metrics.Backend == "sixel" {
		pw := m.cols * m.metrics.CellW
		ph := availRows * m.metrics.CellH
		w, h = fitAspect(pw, ph, targetAspectW/targetAspectH)
	} else {
		w = m.cols
		if m.metrics.Backend == "sextant" {
			h = availRows * 3 // 2x3 sub-pixels per cell
		} else {
			h = availRows * 2
		}
	}
	w = max(w, 64)
	h = max(h, 56)
	w -= w % 2
	h -= h % 2

	var resized bool
	if m.buf == nil {
		m.buf = fb.NewBuffer(w, h)
		resized = true
	} else {
		resized = m.buf.Resize(w, h)
	}
	cw, ch := m.backend.CellsFor(w, h)
	originCol := max((m.cols-cw)/2+1, 1)
	m.layout = render.Frame{
		Buf:       m.buf,
		OriginCol: originCol,
		OriginRow: topRows + 1,
		CellsW:    cw,
		CellsH:    ch,
	}
	if resized {
		// Spawn centered horizontally, three tiles above local ground level.
		spawnTx := worldTilesW / 2
		m.x = float64(spawnTx*tileSize) - float64(m.ball.W)/2
		m.y = float64((terrainHeight(spawnTx) - 3) * tileSize)
		m.vx, m.vy = 60, -45
	}
	m.updateCamera()
	return true
}

func fitAspect(maxW, maxH int, ar float64) (int, int) {
	w := maxW
	h := int(float64(w)/ar + 0.5)
	if h > maxH {
		h = maxH
		w = int(float64(h)*ar + 0.5)
	}
	return w, h
}

func (m *Model) compose() {
	// sky gradient
	for y := 0; y < m.buf.H; y++ {
		t := float64(y) / float64(max(m.buf.H-1, 1))
		m.buf.FillRect(0, y, m.buf.W, 1, lerp(skyTop, skyBottom, t))
	}
	// parallax backdrop, then world, then entities
	m.scene.Draw(m.buf, m.camX, m.camY)
	m.tm.Draw(m.buf, m.camX, m.camY)
	if spr := m.anim.Current(); spr != nil {
		m.buf.Blit(int(m.x)-m.camX, int(m.y)-m.camY, spr)
	} else {
		m.buf.Blit(int(m.x)-m.camX, int(m.y)-m.camY, m.ball)
	}
	m.applyEffects()
	m.buf.FillRect(0, 0, m.buf.W, 1, borderColor)
	m.buf.FillRect(0, m.buf.H-1, m.buf.W, 1, borderColor)
	m.buf.FillRect(0, 0, 1, m.buf.H, borderColor)
	m.buf.FillRect(m.buf.W-1, 0, 1, m.buf.H, borderColor)
}

// applyEffects overlays scanlines and the impact flash. One pass over the
// buffer, deterministic.
func (m *Model) applyEffects() {
	if !m.scanlines && m.flash <= 0 {
		return
	}
	f := float64(m.flash) / 5 * 0.55
	for y := 0; y < m.buf.H; y++ {
		scan := m.scanlines && y%2 == 1
		for x := 0; x < m.buf.W; x++ {
			c := &m.buf.Pix[y*m.buf.W+x]
			if c.A == 0 {
				continue
			}
			switch {
			case scan && f > 0:
				*c = color.RGBA{
					R: shade(mixToWhite(*c, f).R, 0.78),
					G: shade(mixToWhite(*c, f).G, 0.78),
					B: shade(mixToWhite(*c, f).B, 0.78),
					A: 255,
				}
			case scan:
				c.R, c.G, c.B = shade(c.R, 0.78), shade(c.G, 0.78), shade(c.B, 0.78)
			case f > 0:
				*c = mixToWhite(*c, f)
			}
		}
	}
}

func mixToWhite(c color.RGBA, t float64) color.RGBA {
	return color.RGBA{
		R: uint8(float64(c.R) + (255-float64(c.R))*t),
		G: uint8(float64(c.G) + (255-float64(c.G))*t),
		B: uint8(float64(c.B) + (255-float64(c.B))*t),
		A: 255,
	}
}

func shade(v uint8, k float64) uint8 {
	return uint8(float64(v) * k)
}

func (m *Model) present() {
	gameDebug("present buf=%dx%d cam=%d,%d ball=%.0f,%.0f", m.buf.W, m.buf.H, m.camX, m.camY, m.x, m.y)
	m.compose()
	err := m.backend.Present(m.out, m.layout)

	status := hudWarn.Render("ERR")
	if err == nil {
		status = hudGood.Render("ok")
	}
	enh := hudDim.Render("-")
	if m.enhOK {
		enh = hudGood.Render("+")
		if m.releaseOK {
			enh += hudGood.Render("+rel")
		}
	}
	state := "run"
	if m.paused {
		state = "pause"
	}

	// title bar
	fmt.Fprintf(m.out, "\x1b[1;1H\x1b[2K%s%s%s%s",
		hudAccent.Render("◆ blitter"),
		hudDim.Render(" ─ "),
		hudGood.Render(m.backend.Name()),
		hudDim.Render(fmt.Sprintf(" · %dx%d px", m.buf.W, m.buf.H)),
	)

	// status line
	line := fmt.Sprintf("%s %s%s  %s  cam %d,%d  %d layers  snd %s  q quit · space pause · r reset · d debug · arrows drift",
		hudAccent.Render(fmt.Sprintf("%5.1f/%5.1f fps", m.fpsRender, m.fpsSim)),
		status, enh,
		state,
		m.camX, m.camY,
		m.scene.Layers(),
		sndLabel(m.audio),
	)
	hudRow := topRows + m.layout.CellsH + 1
	fmt.Fprintf(m.out, "\x1b[%d;1H\x1b[2K%s\x1b[0m", hudRow, line)
	// debug panel
	if m.debug {
		panel := debugPanelStyle.Render(fmt.Sprintf(
			"pos  %6.1f %6.1f\nvel  %6.1f %6.1f\nanim %s\nblips %d\nbuf  %dx%d",
			m.x, m.y, m.vx, m.vy, m.anim.Name(), m.blips, m.buf.W, m.buf.H,
		))
		for i, ln := range strings.Split(panel, "\n") {
			fmt.Fprintf(m.out, "\x1b[%d;1H\x1b[2K%s", hudRow+1+i, ln)
		}
		m.debugDrawn = debugLines
	} else if m.debugDrawn > 0 {
		for i := 0; i < m.debugDrawn; i++ {
			fmt.Fprintf(m.out, "\x1b[%d;1H\x1b[2K", hudRow+1+i)
		}
		m.debugDrawn = 0
	}

	if ferr := m.out.Flush(); ferr != nil && err == nil {
		err = ferr
	}
	m.presentCnt++
	_ = err
}

func sndLabel(p audio.Player) string {
	if p.Available() {
		return hudGood.Render("on")
	}
	return hudDim.Render("-")
}

func (m *Model) bookkeep(now time.Time) {
	const win = 500 * time.Millisecond
	el := now.Sub(m.winStart)
	if el >= win {
		m.fpsRender = float64(m.presentCnt) / el.Seconds()
		m.fpsSim = float64(m.simCnt) / el.Seconds()
		m.presentCnt = 0
		m.simCnt = 0
		m.winStart = now
	}
}

var gameDebugEnabled = os.Getenv("BLIT_DEBUG") != ""

func gameDebug(format string, args ...any) {
	if gameDebugEnabled {
		dbg.Log("game "+format, args...)
	}
}

func lerp(a, b color.RGBA, t float64) color.RGBA {
	mix := func(x, y uint8) uint8 { return uint8(float64(x) + (float64(y)-float64(x))*t) }
	return color.RGBA{
		R: mix(a.R, b.R),
		G: mix(a.G, b.G),
		B: mix(a.B, b.B),
		A: mix(a.A, b.A),
	}
}

// ---- procedural tiles -------------------------------------------------------

func makeGrassTile(rng *rand.Rand) *fb.Sprite {
	return makeTerrainTile(rng,
		color.RGBA{R: 46, G: 160, B: 67, A: 255},
		color.RGBA{R: 88, G: 188, B: 84, A: 255},
		color.RGBA{R: 121, G: 85, B: 58, A: 255},
		4)
}

func makeFlowerTile(rng *rand.Rand) *fb.Sprite {
	spr := makeGrassTile(rng)
	petals := []color.RGBA{
		{R: 235, G: 87, B: 87, A: 255},
		{R: 250, G: 208, B: 44, A: 255},
		{R: 237, G: 237, B: 240, A: 255},
	}
	for i := 0; i < 3; i++ {
		x, y := 2+rng.Intn(tileSize-4), 1+rng.Intn(3)
		spr.Pix[y*tileSize+x] = petals[rng.Intn(len(petals))]
	}
	return spr
}

func makeDirtTile(rng *rand.Rand) *fb.Sprite {
	return makeTerrainTile(rng,
		color.RGBA{R: 121, G: 85, B: 58, A: 255},
		color.RGBA{R: 141, G: 101, B: 68, A: 255},
		color.RGBA{}, 0)
}

func makeStoneTile(rng *rand.Rand) *fb.Sprite {
	return makeTerrainTile(rng,
		color.RGBA{R: 92, G: 96, B: 108, A: 255},
		color.RGBA{R: 118, G: 122, B: 134, A: 255},
		color.RGBA{}, 0)
}

// makeTerrainTile builds a Size x Size tile: base color with speckles of alt;
// if band>0, the top `band` rows use top/topAlt instead.
func makeTerrainTile(rng *rand.Rand, base, alt, topBand color.RGBA, band int) *fb.Sprite {
	pix := make([]color.RGBA, tileSize*tileSize)
	for y := 0; y < tileSize; y++ {
		var c color.RGBA
		switch {
		case band > 0 && y < band:
			c = topBand
		default:
			c = base
		}
		for x := 0; x < tileSize; x++ {
			pix[y*tileSize+x] = c
		}
	}
	speck := alt
	if speck.A == 0 {
		speck = base
	}
	for i := 0; i < 26; i++ {
		x, y := rng.Intn(tileSize), rng.Intn(tileSize)
		if band > 0 && y < band {
			continue
		}
		pix[y*tileSize+x] = speck
	}
	return fb.NewSprite(tileSize, tileSize, pix)
}

// makeBall builds the static player sprite: a shaded disc.
func makeBall(d int) *fb.Sprite {
	return makeBallFrames(d, 1, 1)[0]
}

// makeBallFrames builds n rotation frames of a shaded disc whose highlight
// orbits the center; dir flips the orbit to match travel direction.
func makeBallFrames(d, n int, dir int) []*fb.Sprite {
	frames := make([]*fb.Sprite, n)
	r := float64(d) / 2
	for f := 0; f < n; f++ {
		theta := 2 * math.Pi * float64(f) / float64(n) * float64(dir)
		lx, ly := math.Cos(theta), math.Sin(theta)
		pix := make([]color.RGBA, d*d)
		for y := 0; y < d; y++ {
			for x := 0; x < d; x++ {
				dx := float64(x) - r + 0.5
				dy := float64(y) - r + 0.5
				dist := (dx*dx + dy*dy) / (r * r)
				i := y*d + x
				switch {
				case dist > 1.0:
					pix[i] = color.RGBA{}
				default:
					// highlight follows the orbiting light direction
					t := 0.5 + 0.5*(dx*lx+dy*ly)/r
					base := lerp(color.RGBA{R: 200, G: 80, B: 160, A: 255},
						color.RGBA{R: 255, G: 150, B: 50, A: 255}, dist)
					hl := math.Max(0, 1-dist*0.7)
					pix[i] = lerp(base, color.RGBA{R: 255, G: 245, B: 200, A: 255}, t*t*hl)
				}
			}
		}
		frames[f] = fb.NewSprite(d, d, pix)
	}
	return frames
}
