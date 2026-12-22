//go:build js && wasm

package main

import (
	"fmt"
	"strconv"
	"strings"
	"syscall/js"
	"time"

	"foldfly/internal/aero"
	"foldfly/internal/app"
	flightpkg "foldfly/internal/flight"
	"foldfly/internal/fold"
	"foldfly/internal/game"
	"foldfly/internal/game/achievements"
	"foldfly/internal/game/career"
	"foldfly/internal/game/competition"
	"foldfly/internal/game/draft"
	"foldfly/internal/game/ghost"
	"foldfly/internal/game/share"
	"foldfly/internal/game/winds"
	"foldfly/internal/i18n"
	"foldfly/internal/model"
	"foldfly/internal/paper"
	"foldfly/internal/paperdata"
	"foldfly/internal/render2d"
	"foldfly/internal/ui"
)

func toGameFlight(f aero.Flight) game.Flight {
	samples := make([]game.Sample, 0, len(f.Samples))
	for _, s := range f.Samples {
		z, psi, phi := s.Z, s.Psi, s.Phi
		vx, vy, vz := s.VX, s.VY, s.VZ
		samples = append(samples, game.Sample{
			T: s.T, X: s.X, Y: s.Y, Pitch: s.Pitch,
			Z: &z, Psi: &psi, Phi: &phi, VX: &vx, VY: &vy, VZ: &vz,
		})
	}
	return game.Flight{
		Distance: f.Distance, Duration: f.Duration, Height: f.Height,
		Landed: f.Landed, Drift: f.Drift, Samples: samples,
	}
}

func (c *controller) simulate(throw game.Throw) (aero.Flight, game.Flight, error) {
	st, err := c.currentFoldState()
	if err != nil {
		return aero.Flight{}, game.Flight{}, err
	}
	prepared, err := c.prepareFlightFor(st, throw)
	if err != nil {
		return aero.Flight{}, game.Flight{}, err
	}
	result, err := flightpkg.Run(prepared)
	if err != nil {
		return aero.Flight{}, game.Flight{}, err
	}
	// Drift is the physics-integrated lateral displacement (flight.Drift),
	// never an app-layer estimate.
	return result, toGameFlight(result), nil
}

// activePaperID/activeGsm resolve the sheet and grammage the next simulation
// must use (TS activeSheet/activeGsm parity): official matches and career
// challenges fly their fixed configuration, free flight uses the selection.
// Mid-flight edits to the selectors therefore cannot change what is settled.
func (c *controller) activePaperID() string {
	if c.comp != nil {
		return c.comp.Paper
	}
	if ch, ok := career.ByID(c.activeChallenge); ok {
		return ch.Paper
	}
	return c.paper
}

func (c *controller) activeGsm() float64 {
	if c.comp != nil {
		return c.comp.Gsm
	}
	if ch, ok := career.ByID(c.activeChallenge); ok {
		return float64(ch.Gsm)
	}
	return float64(c.gsm)
}

// syncSession derives the pure Session from the legacy ownership fields.
// During the progressive replacement the legacy fields stay authoritative;
// this keeps one derivation site so the two views cannot drift apart. A
// design test fly composes with its settling owner (official/career), so
// flightDesign is applied last.
func (c *controller) syncSession() {
	s := app.NewSession()
	switch {
	case c.comp != nil:
		s = s.EnterOfficial(c.comp.ID)
	case c.activeChallenge != "":
		s = s.EnterCareer(c.activeChallenge)
	case c.daily != nil:
		s = s.EnterDaily(c.daily.ch.Date)
	case c.shared:
		s = s.EnterSharedReplay()
	}
	if c.flightDesign {
		s = s.EnterDesignTest()
	}
	// A new session invalidates outstanding throw tokens; a mere ownership
	// refresh inside the same session keeps them.
	if s.Mode != c.pureState.Session.Mode || s.CompID != c.pureState.Session.CompID ||
		s.ChallengeID != c.pureState.Session.ChallengeID || s.DailyDate != c.pureState.Session.DailyDate {
		c.pureState.Session = s
		c.pureState.Tokens.NextSession()
		c.hasSnap = false
	} else {
		c.pureState.Session = s
	}
}

// freezeSnap records the resolved launch as the immutable throw snapshot
// and mirrors it into the legacy lastLaunch/lastPlane fields settlement
// already reads. TrimApplied follows the activeTrim policy: official and
// career flights fly the base aero.
func (c *controller) freezeSnap(launch game.Throw) {
	m := model.Throw{Angle: launch.Angle, Speed: launch.Speed, Wind: launch.Wind, Crosswind: launch.Crosswind}
	trimApplied := c.comp == nil && c.activeChallenge == ""
	next, snap := app.FreezeThrow(c.pureState, m, c.plane, trimApplied)
	c.pureState = next
	c.snap = snap
	c.hasSnap = true
	c.lastLaunch = launch
	c.lastPlane = c.plane
}

// prepareFlightFor folds the given state into the exact flight.Request every
// simulation consumes: preview, throw, drag rehearsal and design test-flight.
// Callers keep their own error wording: the throw path reports invalid launch
// parameters, the design path reports invalid material config.
func (c *controller) prepareFlightFor(st fold.FoldState, launch game.Throw) (flightpkg.Prepared, error) {
	shapeKeep, err := c.simShapeKeep()
	if err != nil {
		return flightpkg.Prepared{}, err
	}
	req := flightpkg.Request{
		Geometry:  st,
		GSM:       c.activeGsm(),
		Trim:      c.activeTrim(),
		ShapeKeep: shapeKeep,
		Throw:     model.Throw{Angle: launch.Angle, Speed: launch.Speed, Wind: launch.Wind, Crosswind: launch.Crosswind},
		Model:     aero.ModelLegacyV7,
	}
	return flightpkg.Prepare(req)
}

// previewKey snapshots every input that feeds a flight simulation, so the
// dashed rehearsal always matches what throw() would fly right now.
func (c *controller) previewKey() string {
	custom := ""
	if c.custom != nil {
		custom = c.custom.ID + "/" + c.custom.CurrentVersionID
	}
	comp := ""
	if c.comp != nil {
		comp = fmt.Sprintf("%s/%d/%d/%s/%t", c.comp.ID, c.comp.CurrentPlayerIndex, c.comp.CurrentRound, c.comp.Status, c.compRecorded)
	}
	// The design snapshot lives and dies with flightDesign, so the flag alone
	// keys it: a test-flight rehearsal must never reuse a preset preview.
	// Trim and link adjustments feed the simulation, so they key it too.
	// The workshop cursor keys it as well: committed offsets change the
	// geometry throw() will fly.
	cursor := c.foldHistory.Cursor
	return fmt.Sprintf("%s|%d/%d|%s|%s|%s|%d|%v|%v|%v|%v|%s|%s|%t|%v|%v",
		c.plane, cursor.Step, cursor.SubOp, custom, c.paper, c.grade, c.gsm,
		c.angle, c.speed, c.wind, c.cross, c.activeChallenge, comp, c.flightDesign,
		c.trim, c.linkAdjustments)
}

// effectiveThrow resolves the launch from the live sliders with the session
// that owns the flight taking precedence: a daily run locks both frozen wind
// channels, an official match locks its turn winds. Preview, drag rehearsal,
// throw and settlement all read this same resolved state.
func (c *controller) effectiveThrow() game.Throw {
	t := competition.EffectiveThrow(game.Throw{Angle: c.angle, Speed: c.speed, Wind: c.wind, Crosswind: c.cross}, c.comp)
	if c.daily != nil {
		t.Wind, t.Crosswind = c.daily.ch.Wind.Head, c.daily.ch.Wind.Cross
	}
	return t
}

// previewFlight returns the dashed-rehearsal trajectory for the current
// configuration, computed with the exact snapshot throw() will use.
// Official matches hide the rehearsal (TS hidePreview parity), so this
// returns nil there. Errors yield nil, never a stale trajectory or a
// blocking error: the throw itself reports invalid configuration.
func (c *controller) previewFlight() *aero.Flight {
	if c.comp != nil {
		return nil
	}
	key := c.previewKey()
	if c.preview != nil && c.previewCacheKey == key {
		return c.preview
	}
	c.previewCacheKey = key
	c.preview = nil
	// A design test-flight rehearses its frozen geometry, not the current
	// fold state (otherwise the dashed line would describe another plane).
	st := c.designSnapshot
	if st == nil {
		current, err := c.currentFoldState()
		if err != nil {
			return nil
		}
		st = &current
	}
	launch := c.effectiveThrow()
	prepared, err := c.prepareFlightFor(*st, launch)
	if err != nil {
		return nil
	}
	result, err := flightpkg.Run(prepared)
	if err != nil {
		return nil
	}
	c.preview = &result
	return c.preview
}

// shareTrim reports the free-flight tuning for outgoing share links (TS
// main.ts:1828 parity: encoded when any of the four knobs is non-zero). It
// reads the same state simTrim applies but never affects the simulation.
func (c *controller) shareTrim() *share.TrimConfig {
	if c.comp != nil || c.activeChallenge != "" || paper.IsDefaultTrim(c.trim) {
		return nil
	}
	return &share.TrimConfig{
		DihedralLeft: c.trim.DihedralLeft, DihedralRight: c.trim.DihedralRight,
		Winglet: c.trim.Winglet, TrailingEdge: c.trim.TrailingEdge,
	}
}

// simShapeKeep maps the selected paper grade to the solver shapeKeep gate
// (TS simOptions material channel parity). The grade source follows TS
// activeGrade: official matches use the match grade, career challenges use
// the challenge grade (already loaded into c.grade), free flight uses c.grade.
// Unknown grades are an error, never a silent fallback (TS paperGrade throws).
func (c *controller) simShapeKeep() (float64, error) {
	grade := c.grade
	if c.comp != nil && c.comp.Grade != nil {
		grade = *c.comp.Grade
	}
	return paper.ShapeKeepForGrade(paper.GradeID(grade))
}

// activeTrim resolves the free-flight wing tuning passed to flight.Prepare
// (TS parity: the global trim applies in free flight only; official matches
// and career challenges fly baseAero). The tuning is seeded by share links and
// hangar customs and edited with the flight-view sliders.
func (c *controller) activeTrim() paper.TrimConfig {
	if c.comp != nil || c.activeChallenge != "" {
		return paper.TrimConfig{}
	}
	return c.trim
}

func (c *controller) throw() {
	// First gesture unlocks the audio context (TS launchNow parity).
	c.sound.apply(c.sound.ctl.Activate())
	// TS parity (main.ts:1482): after a record is committed the arena keeps
	// showing that throw until the next turn starts; re-throwing is blocked.
	if c.comp != nil && c.compRecorded {
		c.notice = c.text("请先进入下一位选手", "Advance to the next player first")
		c.render()
		return
	}
	launch := c.effectiveThrow()
	c.wind, c.cross = launch.Wind, launch.Crosswind
	c.syncSession()
	flight, _, err := c.simulate(launch)
	if err != nil {
		c.notice = c.text("无效的投掷参数", "Invalid throw parameters")
		c.render()
		return
	}
	c.flight = flight
	c.flightElapsed, c.last = 0, 0
	c.done, c.paused = false, false
	// A real throw leaves any design test-flight behind (TS clearFlightSession
	// nulls flightDesign on every new session).
	c.flightDesign = false
	c.designSnapshot = nil
	// TS launchNow parity: the ghost overlay freezes to the pre-throw lookup
	// and any previous celebration ends with the new session. The opened
	// link's quality stops shadowing fresh programs (TS 1487 parity), so a
	// later share re-derives it from the live cursor.
	c.activeGhostPath = c.displayGhostPath()
	c.celebrate = false
	c.sharedFoldQuality = nil
	c.clearCharge()
	// Settlement snapshot (G11-B4): record what flew, with turn winds already
	// resolved. onLanding and everything downstream reads this, never c.*.
	// Stage 2 mirrors the same launch into the immutable ThrowSnapshot with
	// session/throw tokens; lastLaunch/lastPlane stay the settlement source
	// until the progressive replacement completes.
	c.freezeSnap(launch)
	c.setStage("flight")
	c.render()
}

func (c *controller) onLanding() {
	result := toGameFlight(c.flight)
	// The touchdown gets its noise burst (TS drawFlight sound.land parity).
	c.sound.apply(c.sound.ctl.Land())
	cat, err := game.LoadCatalog()
	// TS main.ts:2406 parity: a non-official beaten record lands with a
	// celebration. A daily challenge is its own session (E04) and never
	// triggers the classic record celebration.
	if c.comp == nil && c.daily == nil && result.Landed && !c.flightDesign {
		if prev, ok := c.ghosts[c.lastPlane+"/distance"]; !ok || prev == nil || result.Distance > prev.Distance {
			c.celebrate = true
		}
		if prev, ok := c.ghosts[c.lastPlane+"/duration"]; !ok || prev == nil || result.Duration > prev.Duration {
			c.celebrate = true
		}
	}
	// TS main.ts:2411 parity: only a free flight with the preset program
	// writes the global ghost. Career challenges and freestyle design
	// test-flights never pollute it, and a daily run writes only its own
	// daily best key (D3: daily never overwrites the classic ghost).
	if err == nil && c.comp == nil && c.activeChallenge == "" && !c.flightDesign && c.daily == nil {
		signature := ""
		if p, ok := cat.Plane(c.lastPlane); ok {
			signature = p.Signature
		}
		if signature != "" {
			for _, mode := range []ghost.Mode{ghost.ModeDistance, ghost.ModeDuration} {
				key := ghost.CurrentKey(c.lastPlane, mode, signature)
				_, raw, _, found := ghost.Lookup(c.storageGet, c.lastPlane, mode, signature)
				var current *game.Flight
				if found {
					current, _ = ghost.DecodeGhost(raw, mode)
				}
				// TS bestFlight parity (main.ts:2415): the write happens only
				// when the landing improves the record; an unimproved landing
				// leaves storage untouched.
				if best := ghost.BestFlight(mode, current, &result); best != nil && best != current {
					if !c.storageSet(key, ghost.EncodeGhost(mode, *best)) {
						c.notice = c.text("幽灵记录保存失败：浏览器存储不可用", "Ghost record save failed: browser storage unavailable")
					}
				}
			}
		}
	}
	if c.activeChallenge != "" {
		c.completeChallenge(result)
	}
	if c.daily != nil {
		c.settleDailyBest(result)
	}
	// TS main.ts:2390 parity (!compThrowRecorded): a turn already settled —
	// e.g. by a design test-flight at designFly time — is never recorded twice.
	if c.comp != nil && !c.compRecorded {
		c.recordCompetitionThrow(result)
	}
	c.loadGhosts()
	c.loadAchievements()
}

func (c *controller) completeChallenge(result game.Flight) {
	ch, ok := career.ByID(c.activeChallenge)
	if !ok {
		return
	}
	score := result.Distance
	unit := " m"
	if ch.Event == competition.EventDuration {
		score, unit = result.Duration, " s"
	} else if ch.Event == competition.EventAccuracy {
		target := 14.0
		if ch.TargetLine != nil {
			target = *ch.TargetLine
		}
		score, unit = accuracyMiss(result, target), " m"
	}
	// TS main.ts:2440/2442 parity: success and failure report different notes.
	// A failed challenge must never claim completion or a saved record.
	accuracy := ""
	if ch.Event == competition.EventAccuracy {
		accuracy = c.text("(距靶)", "(off target)")
	}
	goal := c.meta(career.GoalMeta(ch), "")
	if career.IsMet(ch, result.Landed, score) {
		// A beaten career challenge celebrates like a beaten free record.
		c.celebrate = true
		saved := true
		state, changed := career.Complete(c.careerState, ch, score, time.Now().UTC().Format(time.RFC3339))
		if changed {
			c.careerState = state
			if b, err := career.Encode(state); err == nil {
				saved = c.storageSet(career.StorageKey, string(b))
			} else {
				saved = false
			}
		}
		c.challengeResult = i18n.Translate(c.lang, "关卡完成!本次 {score}{unit}{accuracy},目标 {goal} · 已写入生涯进度,回生涯页继续下一关", i18n.Vars{
			"score": fmt.Sprintf("%.2f", score), "unit": unit, "accuracy": accuracy, "goal": goal,
		})
		if !saved {
			c.notice = c.text("生涯进度保存失败：浏览器存储不可用", "Career progress save failed: browser storage unavailable")
		}
	} else {
		c.challengeResult = i18n.Translate(c.lang, "未达标:本次 {score}{unit}{accuracy},目标 {goal} · 调整后再试", i18n.Vars{
			"score": fmt.Sprintf("%.2f", score), "unit": unit, "accuracy": accuracy, "goal": goal,
		})
	}
	c.setText("#challenge-result", c.challengeResult)
}

func accuracyMiss(f game.Flight, target float64) float64 {
	x2 := f.Distance*f.Distance - f.Drift*f.Drift
	x := 0.0
	if x2 > 0 {
		x = sqrt(x2)
	}
	diff := x - target
	if diff < 0 {
		return -diff
	}
	return diff
}

func sqrt(v float64) float64 {
	if v <= 0 {
		return 0
	}
	lo, hi := 0.0, v
	for i := 0; i < 60; i++ {
		mid := (lo + hi) / 2
		if mid*mid > v {
			hi = mid
		} else {
			lo = mid
		}
	}
	return lo
}

func (c *controller) recordCompetitionThrow(result game.Flight) {
	// Settlement reads the throw-time snapshot (G11-B4), never the mutable UI
	// state: mid-flight slider edits cannot rewrite what was settled.
	next := competition.RecordThrow(*c.comp, c.lastLaunch, result)
	if next.Reason != nil {
		c.notice = c.meta(next.Reason, "")
		return
	}
	c.comp = &next.Match
	c.compRecorded = true
	if next.Record.Score != nil {
		c.updatePB(next.Record)
	}
}

func (c *controller) updatePB(record competition.ThrowRecord) {
	if record.Score == nil {
		return
	}
	key := competition.PbKey(c.comp.Event, game.CurrentTags())
	_, raw, _, found := competition.LookupPb(c.storageGet, c.comp.Event)
	var best *competition.PersonalBest
	if found {
		best, _ = competition.DecodePb(raw, c.comp.Event)
	}
	better := best == nil
	if best != nil {
		better = competition.IsLowerBetter(c.comp.Event) && *record.Score < best.Score ||
			!competition.IsLowerBetter(c.comp.Event) && *record.Score > best.Score
	}
	if !better {
		return
	}
	pb := competition.PersonalBest{
		Event: c.comp.Event, Score: *record.Score, Plane: record.Plane,
		PlayerName: c.comp.Players[c.currentPlayerIndex()].Name,
		Seed:       c.comp.Seed, ModelVersion: game.CurrentFlightModelVersion,
		RecordedAt: time.Now().UTC().Format(time.RFC3339),
	}
	if encoded, err := competition.EncodePb(pb); err == nil {
		if !c.storageSet(key, encoded) {
			c.notice = c.text("最佳成绩保存失败：浏览器存储不可用", "Personal best save failed: browser storage unavailable")
		}
	}
}

func (c *controller) currentPlayerIndex() int {
	if c.comp == nil {
		return 0
	}
	return c.comp.CurrentPlayerIndex
}

func (c *controller) loadCareer() {
	raw := c.storageGet(career.StorageKey)
	state, info := career.Decode(raw)
	if state != nil && (info == nil || info.Archive.Comparable) {
		c.careerState = *state
	} else {
		c.careerState = career.CreateState()
	}
	if raw != "" && info != nil && info.Reason != nil && !info.Archive.Comparable {
		c.notice = c.meta(info.Reason, game.NoticeLegacyCareer)
	}
}

func (c *controller) loadGhosts() {
	c.ghosts = map[string]*game.Flight{}
	cat, err := game.LoadCatalog()
	if err != nil {
		return
	}
	index, indexErr := fold.LoadPlaneIndex()
	if indexErr != nil {
		return
	}
	for _, plane := range index.PlaneIDs {
		for _, mode := range []ghost.Mode{ghost.ModeDistance, ghost.ModeDuration} {
			p, ok := cat.Plane(plane)
			if !ok {
				continue
			}
			_, raw, keyInfo, found := ghost.Lookup(c.storageGet, plane, mode, p.Signature)
			if !found {
				continue
			}
			// Defense in depth: the lookup key is already built from the
			// catalog signature, and Verify re-pins the plane/signature
			// binding on every read path (G11-B5 ghost version binding).
			if !keyInfo.Verify(cat) {
				continue
			}
			flight, info := ghost.DecodeGhost(raw, mode)
			if flight != nil && info != nil && info.Archive.Readable {
				c.ghosts[plane+"/"+string(mode)] = flight
			}
		}
	}
}

func (c *controller) loadAchievements() {
	ctx := achievements.AchievementContext{
		Ghosts: map[string]achievements.GhostSummary{}, CompetitionPbs: map[competition.Event]achievements.PBSummary{},
		Career: &c.careerState, HasDesign: c.storageGet("foldfly-design-v1") != "",
	}
	for key, f := range c.ghosts {
		parts := strings.Split(key, "/")
		if len(parts) != 2 {
			continue
		}
		summary := ctx.Ghosts[parts[0]]
		if parts[1] == string(ghost.ModeDistance) {
			v := f.Distance
			if summary.Distance == nil || v > *summary.Distance {
				summary.Distance = &v
			}
		} else {
			v := f.Duration
			if summary.Duration == nil || v > *summary.Duration {
				summary.Duration = &v
			}
		}
		ctx.Ghosts[parts[0]] = summary
	}
	for _, event := range []competition.Event{competition.EventDistance, competition.EventDuration, competition.EventAccuracy} {
		_, raw, _, found := competition.LookupPb(c.storageGet, event)
		if !found {
			continue
		}
		pb, info := competition.DecodePb(raw, event)
		if pb != nil && info != nil && info.Archive.Comparable {
			ctx.CompetitionPbs[event] = achievements.PBSummary{Score: pb.Score, PlayerName: pb.PlayerName}
		}
	}
	c.achievements = achievements.Evaluate(ctx)
}

func (c *controller) startChallenge(id string) {
	ch, ok := career.ByID(id)
	if !ok || !career.IsUnlocked(c.careerState, id) {
		return
	}
	// A career challenge is a new session: end any daily ownership and its
	// in-flight throw before enabling the challenge conditions.
	if c.daily != nil {
		c.abandonFlight()
		c.clearDaily()
	}
	c.activeChallenge = id
	c.plane, c.paper, c.gsm, c.grade = ch.Plane, ch.Paper, ch.Gsm, "copy"
	if ch.Grade != nil {
		c.grade = *ch.Grade
	}
	if ch.Angle != nil {
		c.angle = *ch.Angle
	}
	if ch.Speed != nil {
		c.speed = *ch.Speed
	}
	c.wind, c.cross = ch.Wind, ch.Crosswind
	c.challengeResult = ""
	c.saveConfig()
	// A career challenge is a new session: it ends any official match, like
	// starting a match clears the active challenge.
	c.comp = nil
	c.compRecorded = false
	c.abandonFlight()
	c.gotoFold()
	c.setStage("flight")
	c.render()
}

func (c *controller) startCompetition() {
	// Custom hangar planes cannot enter official matches (TS comp-setup only
	// offers catalog planes): fall back to the classic dart. The custom stays
	// loaded for free flight — the sim bypass ignores it while racing.
	if programs, err := fold.AllPlaneSteps(); err != nil || len(programs[c.plane]) == 0 {
		c.plane = "dart"
		c.notice = c.text("自定机型不能参加正式比赛，已切回经典机型", "Custom planes cannot enter official matches; switched back to the classic dart")
	}
	players := make([]competition.Player, 0, c.compPlayers)
	for i := 0; i < c.compPlayers; i++ {
		name := c.compNames[i]
		if name == "" {
			name = c.text("选手 "+strconv.Itoa(i+1), "Player "+strconv.Itoa(i+1))
		}
		players = append(players, competition.Player{ID: fmt.Sprintf("p%d", i+1), Name: name, Plane: c.plane})
	}
	grade := c.compGrade
	match, reason := competition.CreateMatch(competition.Config{
		Event: c.compEvent, Paper: c.paper, Gsm: float64(c.gsm), Grade: &grade,
		Seed: c.compSeed, Players: players, Rounds: 3,
	})
	if reason != nil {
		c.notice = c.meta(reason, "")
		c.render()
		return
	}
	// Starting an official match ends any daily ownership and its in-flight
	// throw, so daily results can never leak into the match or vice versa.
	if c.daily != nil {
		c.abandonFlight()
		c.clearDaily()
	}
	c.comp = &match
	c.compRecorded = false
	c.abandonFlight()
	c.activeChallenge = ""
	c.setStage("flight")
	c.applyTurn()
	c.render()
}

func (c *controller) applyTurn() {
	if c.comp == nil {
		return
	}
	if turn := competition.CurrentTurn(*c.comp); turn != nil {
		c.wind, c.cross = turn.Wind, turn.Crosswind
	}
}

// abandonFlight discards any in-progress or finished flight and its
// settlement snapshot (TS clearFlightSession flight = null parity).
// Callers start a new session (competition start/abort, next turn,
// career challenge) where the old trajectory must settle nothing.
func (c *controller) abandonFlight() {
	c.flight = aero.Flight{}
	c.flightElapsed, c.last, c.done, c.paused = 0, 0, false, false
	c.lastLaunch, c.lastPlane = game.Throw{}, ""
	c.hasSnap = false
	c.pureState.Tokens.NextSession()
	c.flightDesign = false
	c.designSnapshot = nil
	c.clearCharge()
	c.celebrate = false
	// Leaving the arena silences the wind bed (TS sound.wind(0) parity).
	c.sound.apply(c.sound.ctl.Wind(0))
}

func (c *controller) nextTurn() {
	if c.comp == nil {
		return
	}
	if c.comp.Status == competition.StatusFinished {
		c.setStage("standings")
		c.render()
		return
	}
	c.compRecorded = false
	// Advancing abandons any unrecorded in-flight throw (TS nextTurnHandler
	// sets flight = null): a landing after this point belongs to no turn, so
	// there is nothing to settle and nothing stale to display.
	c.abandonFlight()
	c.applyTurn()
	c.render()
}

func (c *controller) abortCompetition() {
	if c.comp == nil {
		return
	}
	c.comp = nil
	c.compRecorded = false
	c.abandonFlight()
	c.setStage("comp-setup")
	c.render()
}

func (c *controller) renderCompSetup() {
	var b strings.Builder
	for i := 0; i < c.compPlayers; i++ {
		name := ""
		if i < len(c.compNames) {
			name = c.compNames[i]
		}
		b.WriteString(`<label>` + ui.EscapeHTML(c.t("选手")) + ` ` + strconv.Itoa(i+1) + ` <input data-comp-name="` + strconv.Itoa(i) + `" value="` + ui.EscapeAttr(name) + `"></label>`)
	}
	seedLabel := fmt.Sprintf("%s%d %s%+.1f", c.text("R1:", "R1:"), c.compSeed, c.text("±", "±"), windCross(c.compSeed))
	b.WriteString(`<p class="comp-row"><span class="mono">` + ui.EscapeHTML(seedLabel) + `</span></p>`)
	c.setHTML("#comp-players", b.String())
	c.setText("#comp-setup-info", c.gradeName(c.compGrade))
}

func windCross(seed uint32) float64 {
	rounds := winds.GenerateRoundWinds(seed, 1)
	if len(rounds) == 0 {
		return 0
	}
	return rounds[0].Cross
}

func (c *controller) renderStandings() {
	if c.comp == nil {
		return
	}
	m := *c.comp
	unit := eventUnit(m.Event)
	result := competition.ComputeStandingsCurrent(m)
	// Champion banner (TS settlement parity): winner, official personal best
	// and the locked per-round winds that decided it.
	info := c.t("暂无有效成绩")
	if len(result.Standings) > 0 {
		top := result.Standings[0]
		best := "—"
		if top.BestScore != nil {
			best = fmt.Sprintf("%.2f%s", *top.BestScore, unit)
		}
		info = c.text("冠军：", "Champion: ") + top.Player.Name + " · " + best
		if _, raw, _, found := competition.LookupPb(c.storageGet, m.Event); found {
			if pb, _ := competition.DecodePb(raw, m.Event); pb != nil {
				info += " · " + c.text("正式赛个人最佳 ", "Official personal best ") + fmt.Sprintf("%.2f%s", pb.Score, unit)
			}
		}
		winds := make([]string, 0, len(m.RoundWinds))
		for i, w := range m.RoundWinds {
			winds = append(winds, fmt.Sprintf("R%d %+.1f/%+.1fm/s", i+1, w.Head, w.Cross))
		}
		if len(winds) > 0 {
			info += " · " + c.text("每轮锁定风场：", "Locked round winds: ") + strings.Join(winds, " · ")
		}
	}
	c.setText("#standings-info", info)
	var b strings.Builder
	for _, s := range result.Standings {
		byRound := map[int]string{}
		for _, r := range s.Throws {
			if r.Score != nil {
				byRound[r.Round] = fmt.Sprintf("%.2f", *r.Score)
			} else {
				byRound[r.Round] = "—"
			}
		}
		b.WriteString(`<tr><td>` + strconv.Itoa(s.Rank) + `</td><td>` + ui.EscapeHTML(s.Player.Name) + `</td><td>` +
			ui.EscapeHTML(c.planeName(s.Player.Plane)) + `</td>`)
		for round := 1; round <= m.Rounds; round++ {
			cell, ok := byRound[round]
			if !ok {
				cell = "—"
			}
			b.WriteString(`<td>` + cell + `</td>`)
		}
		best := "—"
		if s.BestScore != nil {
			best = fmt.Sprintf("%.2f", *s.BestScore)
		}
		b.WriteString(`<td>` + best + `</td></tr>`)
	}
	c.setHTML(".standings-table tbody", b.String())
}

// eventUnit reports the scoring unit (TS settlement unit parity).
func eventUnit(event competition.Event) string {
	if event == competition.EventDuration {
		return " s"
	}
	return " m"
}

// comparisonEntries rebuilds the best trajectories for the settlement
// overlay (TS compThrowFlights-or-resimulate parity): records carry no
// samples, so each best throw is re-simulated through the locked match
// environment. Entries without a simulatable best are skipped, never
// approximated.
func (c *controller) comparisonEntries() []render2d.ComparisonEntry {
	if c.comp == nil {
		return nil
	}
	m := *c.comp
	programs, err := fold.AllPlaneSteps()
	if err != nil {
		return nil
	}
	sheetPaper, ok := paperdata.PaperByID(m.Paper)
	if !ok {
		return nil
	}
	sheet := fold.Sheet{Width: sheetPaper.Width, Height: sheetPaper.Height}
	grade := "copy"
	if m.Grade != nil {
		grade = *m.Grade
	}
	keep, err := paper.ShapeKeepForGrade(paper.GradeID(grade))
	if err != nil {
		return nil
	}
	unit := eventUnit(m.Event)
	result := competition.ComputeStandingsCurrent(m)
	out := []render2d.ComparisonEntry{}
	for _, s := range result.Standings {
		if s.BestThrow == nil || s.BestThrow.Score == nil {
			continue
		}
		steps := programs[s.BestThrow.Plane]
		if len(steps) == 0 {
			continue
		}
		st, err := fold.Replay(sheet, len(steps), steps)
		if err != nil {
			continue
		}
		launch := s.BestThrow.Launch
		prepared, err := flightpkg.Prepare(flightpkg.Request{
			Geometry: st, GSM: m.Gsm, ShapeKeep: keep,
			Throw: model.Throw{Angle: launch.Angle, Speed: launch.Speed, Wind: launch.Wind, Crosswind: launch.Crosswind},
			Model: aero.ModelLegacyV7,
		})
		if err != nil {
			continue
		}
		flight, err := flightpkg.Run(prepared)
		if err != nil {
			continue
		}
		samples := make([]render2d.FlightSample, 0, len(flight.Samples))
		for _, sample := range flight.Samples {
			samples = append(samples, render2d.FlightSample{T: sample.T, X: sample.X, Y: sample.Y})
		}
		out = append(out, render2d.ComparisonEntry{
			Label:     fmt.Sprintf("#%d %s (%s)", s.Rank, s.Player.Name, c.planeName(s.Player.Plane)),
			Samples:   samples,
			Distance:  flight.Distance,
			ScoreText: fmt.Sprintf("%.2f%s", *s.BestThrow.Score, unit),
		})
	}
	return out
}

func (c *controller) shareFlight() {
	cat, err := game.LoadCatalog()
	if err != nil {
		return
	}
	p, ok := cat.Plane(c.plane)
	if !ok {
		return
	}
	fe, fm := game.CurrentFoldEngineVersion, game.CurrentFlightModelVersion
	// TS main.ts:1816-1832 parity: the link carries grade, trim (when the
	// hangar trim is non-default), the active challenge and the settled
	// result. Crosswind is omitted when zero so decoding resets it.
	// The link carries the program's full step count (TS main.ts:1829), not
	// the in-progress fold cursor: decoding validates Step == plane.Steps.
	grade := c.grade
	var cross *float64
	if c.cross != 0 {
		cross = &c.cross
	}
	shared := share.SharedFlight{
		Version: 1, Plane: c.plane, Paper: c.paper, Gsm: float64(c.gsm),
		Angle: c.angle, Speed: c.speed, Wind: c.wind, Crosswind: cross,
		Grade: &grade, Step: p.Steps, FoldSignature: p.Signature,
		FoldEngineVersion: &fe, ModelVersion: &fm,
	}
	if sharedTrim := c.shareTrim(); sharedTrim != nil {
		shared.Trim = sharedTrim
	}
	if c.activeChallenge != "" {
		shared.Challenge = &c.activeChallenge
	}
	// TS main.ts:1828 parity: a hand-folded program below perfect quality
	// says so in the link (official/career/design-test flights are perfect
	// by construction, main.ts:1350).
	if q := c.shareFoldQualityValue(); q != nil {
		shared.FoldQuality = q
	}
	if c.done {
		finished := toGameFlight(c.flight)
		shared.Result = share.ResultForShare(&finished, true, nil)
	}
	hash, err := share.EncodeFlight(shared)
	if err != nil {
		return
	}
	safe(func() js.Value {
		js.Global().Get("location").Set("hash", hash)
		return js.Undefined()
	})
	c.shared = true
	c.render()
	c.clipboardShareFeedback("#share")
}

// shareFoldQualityValue mirrors the TS usesWorkshopFolds gate
// (main.ts:1350): official matches, career challenges, design test-flights
// and loaded customs fly at perfect quality; a free workshop keeps the
// opened link's value, falling back to the live cursor's mean score.
func (c *controller) shareFoldQualityValue() *float64 {
	if c.comp != nil || c.activeChallenge != "" || c.flightDesign || c.custom != nil {
		return nil
	}
	if c.sharedFoldQuality != nil {
		return c.sharedFoldQuality
	}
	program, err := c.foldProgram()
	if err != nil {
		return nil
	}
	q := draft.SnapshotQuality(program, c.foldHistory.Cursor)
	if q >= 1 {
		return nil
	}
	out := q
	return &out
}

// clipboardShareFeedback mirrors the TS share then-chains
// (main.ts:824/1834): the pressed button reports whether the link reached
// the clipboard, and a missing clipboard falls back to the address-bar hint.
func (c *controller) clipboardShareFeedback(selector string) {
	okText, failText := c.t("链接已复制"), c.t("请复制地址栏链接")
	href := c.globalString(func() js.Value { return js.Global().Get("location").Get("href") })
	var onOK, onFail js.Func
	release := func() {
		onOK.Release()
		onFail.Release()
	}
	onOK = js.FuncOf(func(this js.Value, args []js.Value) any {
		defer func() { _ = recover() }()
		c.setText(selector, okText)
		release()
		return nil
	})
	onFail = js.FuncOf(func(this js.Value, args []js.Value) any {
		defer func() { _ = recover() }()
		c.setText(selector, failText)
		release()
		return nil
	})
	p, good := safe(func() js.Value {
		return js.Global().Get("navigator").Get("clipboard").Call("writeText", href)
	})
	if !good || p.Type() != js.TypeObject {
		release()
		c.setText(selector, failText)
		return
	}
	if _, good := safe(func() js.Value {
		p.Call("then", onOK, onFail)
		return js.Undefined()
	}); !good {
		release()
		c.setText(selector, failText)
	}
}
