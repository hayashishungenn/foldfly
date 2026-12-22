//go:build js && wasm

package main

import (
	"encoding/json"
	"strconv"
	"strings"
	"syscall/js"

	"foldfly/internal/aero"
	"foldfly/internal/app"
	flightpkg "foldfly/internal/flight"
	"foldfly/internal/fold"
	"foldfly/internal/game"
	"foldfly/internal/game/career"
	"foldfly/internal/game/competition"
	"foldfly/internal/game/customplane"
	"foldfly/internal/game/draft"
	"foldfly/internal/game/share"
	"foldfly/internal/i18n"
	"foldfly/internal/paper"
	foldjs "foldfly/internal/platform/js"
	"foldfly/internal/render2d"
)

// controller is the single owner of UI state. Engine work stays in the pure
// internal packages; this file only coordinates DOM, storage and those rules.
type controller struct {
	bridge *foldjs.Bridge
	lang   i18n.Language

	paper  string
	plane  string
	custom *customplane.Plane
	gsm    int
	grade  string
	// trim is the free-flight wing tuning (TS global trim parity): it applies
	// in free flight only, seeded by share links and hangar customs, edited
	// with the flight-view sliders. linkAdjustments carries decoded share-link
	// crease offsets for preset programs (G11-C); the workshop recorder that
	// would produce them interactively is still open (C-7).
	trim            paper.TrimConfig
	linkAdjustments fold.Adjustments
	angle           float64
	speed           float64
	wind            float64
	cross           float64
	rate            float64

	stage string
	state fold.FoldState

	flight        aero.Flight
	flightElapsed float64
	last          float64
	paused        bool
	// pausedByVisibility marks an auto-pause from visibilitychange so only
	// that pause auto-resumes (A04); a manual pause stays paused.
	pausedByVisibility bool
	done               bool
	shared             bool
	notice             string
	// preview is the dashed-rehearsal trajectory for the current
	// configuration (G11-B3); previewCacheKey snapshots every input that feeds it.
	preview         *aero.Flight
	previewCacheKey string
	// lastLaunch/lastPlane snapshot what actually flew (throw-time values).
	// Settlement (G11-B4) reads only this snapshot, never the mutable UI
	// state, so mid-flight slider/paper edits cannot rewrite history.
	lastLaunch game.Throw
	lastPlane  string
	// flightDesign marks a freestyle design test-flight (G11-B5): its landing
	// never writes the classic ghost (TS 2411 !flightDesign parity) but still
	// settles an in-progress official turn or career challenge like TS.
	flightDesign bool
	// designSnapshot freezes the design geometry at test time so the dashed
	// rehearsal keeps matching what actually flew (B3 preview key promise),
	// even if the workbench is edited afterwards.
	designSnapshot *fold.FoldState
	// charging/drag* is the drag-to-throw slingshot state (E-2): the anchor
	// in 960x600 canvas space, the active pointer, and the resolved throw.
	// Sliders keep their values until release; dragFlight rehearses the
	// dragged values without touching the cached dashed preview.
	charging        bool
	chargeHasID     bool
	chargePointerID int
	chargeAnchor    render2d.Point
	dragAngle       float64
	dragSpeed       float64
	dragRatio       float64
	dragReady       bool
	dragPointer     render2d.Point
	dragPull        render2d.Point
	dragFlight      *aero.Flight
	// Fold workshop live state (C-7/C-8/C-11): the cursor plus committed
	// per-crease scores, the manual/auto fold mode, hint and drag status,
	// the intra-step animation progress, and draft persistence. savedDraft
	// is the last comparable draft (start fresh when nil); freeChallenge
	// round-trips the draft's distance/duration selector.
	foldHistory        draft.History
	savedDraft         *draft.WorkshopDraft
	manualMode         bool
	foldHint           bool
	foldProgress       float64
	dragStatus         fold.DragStatus
	foldAnimating      bool
	autoFold           bool
	workshopDraftSaved bool
	freeChallenge      string
	// Fold hand-drag gesture state (C-7): the active pointer, its press
	// point in sheet coordinates, the resolved target and the program it
	// was resolved against (for the commit-time next-cursor step).
	foldDragOn      bool
	foldDragID      int
	foldDragStart   fold.Point
	foldDragTarget  *fold.InteractiveTarget
	foldDragProgram []fold.FoldStep
	// Keyboard scored folding (C01): the virtual grab point and the target
	// it was resolved against; Enter commits through commitFoldDrag so the
	// offset/score path matches a pointer release exactly.
	foldKeyOn      bool
	foldKeyPoint   fold.Point
	foldKeyTarget  *fold.InteractiveTarget
	foldKeyProgram []fold.FoldStep
	// designRedo holds creases undone from the freestyle workbench (C03):
	// designUndo pushes, designRedo pops, any new crease clears it.
	designRedo []share.Crease
	// Auto-demo loop state (C-8): the repeating single-step advance, its
	// 250ms chain timer and the full-step animation flag consumed by draw.
	// foldForceFull mirrors the TS drawFold forceFullStepAnim argument:
	// whole-step auto ticks animate from sub-op 0 with a non-manual
	// interaction input.
	foldForceFull bool
	autoTimerID   int
	autoTimerOn   bool
	autoTimerFn   js.Func
	// activeGhostPath freezes the ghost overlay at throw time (TS activeGhost
	// parity); celebrate marks a beaten-record landing for the confetti pass.
	activeGhostPath *render2d.FlightPath
	celebrate       bool

	design      share.Design
	designFirst *[2]float64
	// designHover is the magnet-snapped hover point on the design canvas
	// (D-13): TS drawDesignCanvas draws the gold snap ring from the hover
	// snap state, while Go has no snapPoint engine, so the ring only covers
	// the two magnets the click path honors (center axis, grid).
	designHover *designHoverMark
	// designKind/designLayer/designOpen mirror the TS freestyle workbench
	// toggles (valley|mountain, all|top, unfold-after-fold). designOpen was
	// previously declared but never wired; D-1 puts it to its TS use.
	designKind   string
	designLayer  string
	designSnap   bool
	designOpen   bool
	designNotice string

	hangar       []customplane.Plane
	quarantine   []string
	hangarOpen   bool
	hangarPick   string
	hangarSearch string
	hangarNotice string
	hangarJSON   string

	careerState     career.State
	activeChallenge string
	challengeResult string

	comp        *competition.Match
	compEvent   competition.Event
	compPlayers int
	compGrade   string
	compSeed    uint32
	compNames   []string
	// compRecorded mirrors TS compThrowRecorded: a throw was committed and
	// the next turn has not started yet, so the banner must show the recorded
	// snapshot (TS C-03 "reviewing"), not the already-advanced turn.
	compRecorded bool

	ghosts       map[string]*game.Flight
	achievements map[string]bool
	// view3d is the optional Three.js presentation switch (C05): 2D stays
	// the default and the authority; the bridge only consumes the same
	// flight the 2D canvas draws. bridge3d/bridge3dTried cache the lazy
	// factory outcome so a failed load never retries per frame.
	view3d        bool
	view3dStatus  string
	bridge3d      js.Value
	bridge3dOK    bool
	bridge3dTried bool
	// bridgeStatusFn is the live onStatus callback handed to the bridge.
	// It must stay unreleased while the bridge exists (contextlost path);
	// disposeBridge3D releases it. hasBridgeStatusFn tracks liveness
	// because js.Func is a value type and cannot be nilled.
	bridgeStatusFn    js.Func
	hasBridgeStatusFn bool
	// bridgeGeomRev is the geometry revision last uploaded to the bridge;
	// unchanged revisions skip the setPlane round-trip.
	bridgeGeomRev string
	// camMode is the 2D camera presentation (D03): side|follow|top|pano.
	// It only changes render2d options; physics and scores are untouched.
	camMode string
	// daily marks the active daily challenge session (E04): nil outside a
	// daily flight, otherwise it owns the frozen challenge, the pre-daily
	// free-flight winds restored on exit and the retained best.
	daily *dailySession
	// sound owns the Web Audio bridge state (E-1). The event sequences come
	// from internal/audio; this field only carries the context across frames.
	sound audioPlayer
	// sharedResult carries the score embedded in an opened #flight= link,
	// compared against the local replay (TS sharedResult/MatchesSharedResult).
	// sharedFoldQuality is the link's fold quality, if any (TS
	// sharedFoldQuality parity, main.ts:491): the simulator stays at the
	// C-13 quality-1 baseline, but the value round-trips so re-sharing a
	// received link never silently drops it.
	sharedResult      *game.Result
	sharedFoldQuality *float64

	// Pure session state (stage 2): ownership and throw tokens live in
	// internal/app; the scattered c.comp/c.daily/c.activeChallenge/
	// c.flightDesign/c.shared fields stay authoritative for settlement
	// until the progressive replacement completes, and syncSession keeps
	// the two views from drifting. snap is the frozen throw the
	// settlement path reads; it mirrors lastLaunch/lastPlane with the
	// session/throw tokens that make stale async callbacks detectable.
	pureState app.State
	snap      app.ThrowSnapshot
	hasSnap   bool
	// lastPrepared is the geometry the current flight was simulated from;
	// the analysis wiring (stage 5) derives polar/telemetry from it so
	// display never re-extracts geometry behind the solver's back.
	lastPrepared  flightpkg.Prepared
	hasLastPrep   bool
	polarCache    *render2d.PolarCurve
	polarCacheKey string

	raf js.Func
}

func main() {
	registerFixedSampleProbe()
	c := &controller{
		lang: i18n.ZH, paper: "a4", plane: "dart", gsm: 80, grade: "copy",
		angle: 20, speed: 12, rate: 1, stage: "paper", designSnap: true,
		designKind: "valley", designLayer: "all",
		compEvent: competition.EventDistance, compPlayers: 2, compGrade: "copy",
		compSeed: 2026, compNames: []string{"", ""},
		ghosts: map[string]*game.Flight{}, achievements: map[string]bool{},
		sound: newAudioPlayer(), manualMode: true, freeChallenge: "distance",
		foldHistory: draft.CreateHistory(), workshopDraftSaved: true,
		design:    share.Design{Version: 1, Sheet: "a4", Name: "我的纸飞机", Creases: []share.Crease{}},
		pureState: app.NewState(),
	}
	c.bridge = foldjs.New()
	c.restore()
	c.loadAll()
	c.mount()
	c.bind()
	c.render()
	c.startLoop()
	<-make(chan struct{})
}

func (c *controller) t(key string) string { return i18n.T(c.lang, key) }

func (c *controller) meta(m *game.Meta, fallback string) string {
	if m == nil {
		return c.t(fallback)
	}
	return i18n.TMeta(c.lang, &i18n.Meta{Key: m.Key, Vars: m.Vars, VarsAreKeys: m.VarsAreKeys}, fallback)
}

// text covers a handful of UI phrases that postdate the embedded
// dictionaries; both variants are language tokens owned by this application.
func (c *controller) text(zh, en string) string {
	if c.lang == i18n.EN {
		return en
	}
	return zh
}

func (c *controller) restore() {
	if saved := c.storageGet("foldfly-lang"); saved == "en" {
		c.lang = i18n.EN
	}
	if saved := c.storageGet("foldfly-g11-config"); saved != "" {
		var cfg struct {
			Paper     string  `json:"paper"`
			Plane     string  `json:"plane"`
			GSM       int     `json:"gsm"`
			Grade     string  `json:"grade"`
			Angle     float64 `json:"angle"`
			Speed     float64 `json:"speed"`
			Wind      float64 `json:"wind"`
			Crosswind float64 `json:"crosswind"`
		}
		if json.Unmarshal([]byte(saved), &cfg) == nil {
			if cfg.Paper != "" {
				c.paper = cfg.Paper
			}
			if cfg.Plane != "" {
				c.plane = cfg.Plane
			}
			if cfg.GSM > 0 {
				c.gsm = cfg.GSM
			}
			if cfg.Grade != "" {
				c.grade = cfg.Grade
			}
			c.angle, c.speed, c.wind, c.cross = cfg.Angle, cfg.Speed, cfg.Wind, cfg.Crosswind
		}
	}
	rate, ok := safeString(func() js.Value { return js.Global().Get("sessionStorage").Call("getItem", "fly-rate") })
	if ok {
		if v, err := strconv.ParseFloat(rate, 64); err == nil && v >= 1 && v <= 50 {
			c.rate = v
		}
	}
	hash := c.globalString(func() js.Value { return js.Global().Get("location").Get("hash") })
	if strings.HasPrefix(hash, "#flight=") {
		shared, info := share.DecodeFlight(hash)
		if shared != nil && !info.Invalid {
			c.applyShared(shared)
			c.shared = true
			c.setStage("ready")
		} else if info != nil {
			c.notice = c.meta(info.Reason, game.NoticeShareInvalid)
		}
	}
	if strings.HasPrefix(hash, "#design=") {
		design, info := share.DecodeDesign(hash)
		if design == nil || (info != nil && info.Invalid) {
			c.notice = c.t(game.NoticeDesignInvalid)
			c.design = share.Design{Version: 1, Sheet: "a4", Name: c.text("我的纸飞机", "My plane"), Creases: []share.Crease{}}
		} else {
			c.design = *design
			c.designNotice = ""
			c.setStage("design")
		}
	}
}

func (c *controller) applyShared(s *share.SharedFlight) {
	if s.Plane != "" {
		c.plane = s.Plane
	}
	c.paper, c.gsm = s.Paper, int(s.Gsm)
	c.angle, c.speed, c.wind = s.Angle, s.Speed, s.Wind
	// TS main.ts:490 parity: an absent crosswind resets to zero instead of
	// keeping a stale slider value.
	if s.Crosswind != nil {
		c.cross = *s.Crosswind
	} else {
		c.cross = 0
	}
	if s.Grade != nil {
		c.grade = *s.Grade
	}
	// The free-challenge selector (TS `challenge`) has no Go counterpart yet
	// (G11-A matrix item): the link challenge is validated but not applied.
	c.sharedResult = s.Result
	// The link's fold quality rides along for re-share fidelity; the
	// simulator holds the C-13 quality-1 baseline either way.
	c.sharedFoldQuality = s.FoldQuality
	// TS main.ts:484-486 parity: a link's workshop tuning becomes the current
	// tuning. Trim seeds the free-flight sliders; crease offsets ride the
	// preset program through AdjustProgram. Fold quality has no simulation
	// effect on either side (TS qualityForModel defaults to 1), so unlike B5
	// it needs no warning: there is nothing to diverge.
	if s.Trim != nil {
		if validated, err := paper.ValidateTrim(paper.TrimConfig{
			DihedralLeft: s.Trim.DihedralLeft, DihedralRight: s.Trim.DihedralRight,
			Winglet: s.Trim.Winglet, TrailingEdge: s.Trim.TrailingEdge,
		}); err == nil {
			c.trim = validated
		} else {
			c.trim = paper.TrimConfig{}
		}
	} else {
		c.trim = paper.TrimConfig{}
	}
	c.linkAdjustments = nil
	if len(s.Creases) > 0 {
		out := make(fold.Adjustments, len(s.Creases))
		for key, crease := range s.Creases {
			out[key] = fold.CreaseOffset{AX: crease.AX, AY: crease.AY, BX: crease.BX, BY: crease.BY}
		}
		c.linkAdjustments = out
	}
}

func (c *controller) saveConfig() {
	wind, cross := c.wind, c.cross
	if c.daily != nil {
		// A daily session freezes its own winds in memory; the persisted
		// free-flight config keeps the pre-daily wind values so adjusting
		// angle/speed during a daily run and reloading after exit never
		// inherits the daily conditions.
		wind, cross = c.daily.prevWind, c.daily.prevCross
	}
	data, _ := json.Marshal(map[string]any{
		"paper": c.paper, "plane": c.plane, "gsm": c.gsm, "grade": c.grade,
		"angle": c.angle, "speed": c.speed, "wind": wind, "crosswind": cross,
	})
	c.storageSet("foldfly-g11-config", string(data))
}

// safe wraps every call that can throw a JS exception (notably a storage
// exception injected by the C-04 regression test).
func safe(fn func() js.Value) (out js.Value, ok bool) {
	defer func() {
		if recover() != nil {
			out, ok = js.Undefined(), false
		}
	}()
	return fn(), true
}

func safeString(fn func() js.Value) (string, bool) {
	v, ok := safe(fn)
	if !ok || v.Type() != js.TypeString {
		return "", false
	}
	return v.String(), true
}

func (c *controller) globalString(fn func() js.Value) string {
	v, _ := safeString(fn)
	return v
}

func (c *controller) storageGet(key string) string {
	v, _ := safeString(func() js.Value { return c.bridge.Global().Get("localStorage").Call("getItem", key) })
	return v
}

func (c *controller) storageSet(key, value string) bool {
	ok := true
	safe(func() js.Value {
		c.bridge.Global().Get("localStorage").Call("setItem", key, value)
		return js.Undefined()
	})
	return ok && c.storageGet(key) == value
}

func (c *controller) docString(fn func() js.Value) string {
	v, _ := safeString(fn)
	return v
}

func (c *controller) query(selector string) (js.Value, bool) {
	return safe(func() js.Value { return c.bridge.Document().Call("querySelector", selector) })
}

func (c *controller) all(selector string) []js.Value {
	list, ok := safe(func() js.Value { return c.bridge.Document().Call("querySelectorAll", selector) })
	if !ok {
		return nil
	}
	out := make([]js.Value, list.Length())
	for i := range out {
		out[i] = list.Index(i)
	}
	return out
}

func (c *controller) setText(selector, value string) {
	safe(func() js.Value {
		if node, ok := c.query(selector); ok && node.Truthy() {
			node.Set("textContent", value)
		}
		return js.Undefined()
	})
}

func (c *controller) setHTML(selector, value string) {
	safe(func() js.Value {
		if node, ok := c.query(selector); ok && node.Truthy() {
			node.Set("innerHTML", value)
		}
		return js.Undefined()
	})
}

// setDisabled toggles the disabled attribute on every match, used for the
// TS flightView locks parity: sliders the throw will override are locked
// instead of silently ignored.
func (c *controller) setDisabled(selector string, disabled bool) {
	for _, node := range c.all(selector) {
		n := node
		safe(func() js.Value {
			if disabled {
				n.Call("setAttribute", "disabled", "true")
			} else {
				n.Call("removeAttribute", "disabled")
			}
			return js.Undefined()
		})
	}
}

func (c *controller) setAttr(selector, name, value string) {
	safe(func() js.Value {
		if node, ok := c.query(selector); ok && node.Truthy() {
			node.Call("setAttribute", name, value)
		}
		return js.Undefined()
	})
}

func (c *controller) removeAttr(selector, name string) {
	safe(func() js.Value {
		if node, ok := c.query(selector); ok && node.Truthy() {
			node.Call("removeAttribute", name)
		}
		return js.Undefined()
	})
}

func (c *controller) value(selector string) string {
	return c.docString(func() js.Value {
		if node, ok := c.query(selector); ok && node.Truthy() {
			return node.Get("value")
		}
		return js.Undefined()
	})
}

func (c *controller) visible(selector string, show bool) {
	if show {
		c.removeAttr(selector, "hidden")
	} else {
		c.setAttr(selector, "hidden", "")
	}
}

func (c *controller) on(id, event string, fn func(js.Value)) {
	c.bridge.On(id, event, func(e js.Value) {
		defer func() { _ = recover() }()
		fn(e)
	})
}

func (c *controller) dataset(node js.Value, key string) string {
	v, _ := safeString(func() js.Value { return node.Get("dataset").Get(key) })
	return v
}

func (c *controller) closest(node js.Value, selector string) (js.Value, bool) {
	return safe(func() js.Value {
		if !node.Truthy() {
			return js.Null()
		}
		return node.Call("closest", selector)
	})
}

func (c *controller) startLoop() {
	c.raf = js.FuncOf(func(this js.Value, args []js.Value) any {
		defer func() { _ = recover() }()
		if len(args) > 0 {
			c.tick(args[0].Float())
		}
		c.bridge.ScheduleRAF(c.raf)
		return nil
	})
	c.bridge.ScheduleRAF(c.raf)
}

func (c *controller) tick(now float64) {
	if c.stage != "flight" || c.done || c.paused || c.flight.Duration <= 0 {
		return
	}
	// A hidden document must not keep the playback clock running (A04):
	// visibilitychange pauses explicitly, and this guard covers the window
	// before that event lands so elapsed time never jumps on return.
	if hidden := js.Global().Get("document").Get("hidden"); hidden.Truthy() {
		return
	}
	if c.last == 0 {
		c.last = now
	}
	c.flightElapsed += ((now - c.last) / 1000) * c.rate
	c.last = now
	if !c.done && c.flightElapsed >= c.flight.Duration {
		c.flightElapsed = c.flight.Duration
		c.done = true
		c.onLanding()
		c.render()
		return
	}
	c.draw()
}

func (c *controller) loadAll() {
	c.loadCareer()
	c.loadHangar()
	c.loadGhosts()
	c.loadAchievements()
	c.loadWorkshopDraft()
}
