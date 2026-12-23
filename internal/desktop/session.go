// Package desktop is the pure-Go session controller for the native Godot
// front end. It owns screen transitions, selection state, frozen flight
// identity, history/draft persistence rules and calls the same authoritative
// kernel packages as the web app (fold.Replay -> flight.Prepare/Run,
// paper, draft, challenge). It never imports syscall/js, DOM, Godot or a
// renderer; the scene renders whatever StateView reports and never computes
// scores or physics itself.
//
// Persistence: the controller works on an injected game.Storage (a key/value
// snapshot supplied by the platform adapter). Keys follow the shared game
// generation rules: drafts go through internal/game/draft (current key only),
// history lives at a generation-tagged key written with game.WriteCurrent;
// archived generations stay byte-for-byte untouched and are never mixed in.
package desktop

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"time"

	"foldfly/internal/aero"
	"foldfly/internal/app"
	"foldfly/internal/flight"
	"foldfly/internal/fold"
	"foldfly/internal/game"
	"foldfly/internal/game/challenge"
	"foldfly/internal/game/draft"
	"foldfly/internal/model"
	"foldfly/internal/paper"
	"foldfly/internal/paperdata"
	"foldfly/internal/platform/godot"
)

// Screens of the native single-window flow.
const (
	ScreenHome    = "home"
	ScreenPaper   = "paper"
	ScreenFold    = "fold"
	ScreenLaunch  = "launch"
	ScreenFlight  = "flight"
	ScreenResult  = "result"
	ScreenHistory = "history"
)

// Gameplay input bounds shared with the web sliders and internal/game.
const (
	MinAngle     = 0.0
	MaxAngle     = 75.0
	MinSpeed     = 6.0
	MaxSpeed     = 28.0
	MaxWind      = 4.0
	MaxCrosswind = 4.0

	HistoryBaseKey  = "foldfly-flight-history-v1"
	HistoryVersion  = 1
	HistoryLimit    = 20
	historyMaxBytes = 4 << 20
)

// Action is one scene intent. Fields irrelevant to the action kind must be
// zero (the contract validates this), so a typo cannot silently piggyback on
// another action.
type Action struct {
	Type      string   `json:"type"`
	PlaneID   string   `json:"planeId,omitempty"`
	PaperID   string   `json:"paperId,omitempty"`
	GSM       *float64 `json:"gsm,omitempty"`
	Grade     string   `json:"grade,omitempty"`
	Step      *int     `json:"step,omitempty"`
	Angle     *float64 `json:"angle,omitempty"`
	Speed     *float64 `json:"speed,omitempty"`
	Wind      *float64 `json:"wind,omitempty"`
	Crosswind *float64 `json:"crosswind,omitempty"`
	ID        string   `json:"id,omitempty"`
}

// CreaseAdjustment mirrors fold.CreaseOffset with JSON field names.
type CreaseAdjustment struct {
	AX float64 `json:"ax"`
	AY float64 `json:"ay"`
	BX float64 `json:"bx"`
	BY float64 `json:"by"`
}

// StepView describes the next fold step to perform. LineA/LineB are the
// normalized (0..1 of sheet width/height) endpoints of the step's first
// crease line for the fold diagram; they are presentation hints resolved from
// the embedded program, never physics input.
type StepView struct {
	Index       int        `json:"index"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Kind        string     `json:"kind"`
	Unfold      bool       `json:"unfold"`
	OpCount     int        `json:"opCount"`
	HasLine     bool       `json:"hasLine"`
	LineA       [2]float64 `json:"lineA"`
	LineB       [2]float64 `json:"lineB"`
}

// MaterialView is the material profile summary for the selected paper.
type MaterialView struct {
	ThicknessUm  float64 `json:"thicknessUm"`
	BendingMdMnM float64 `json:"bendingMdMnM"`
	BendingCdMnM float64 `json:"bendingCdMnM"`
	Anisotropy   float64 `json:"anisotropy"`
	MinRadiusMm  float64 `json:"minRadiusMm"`
	CrispnessPct float64 `json:"crispnessPct"`
	BulkDensity  float64 `json:"bulkDensity"`
}

// ThrowView is the editable launch configuration.
type ThrowView struct {
	Angle     float64 `json:"angle"`
	Speed     float64 `json:"speed"`
	Wind      float64 `json:"wind"`
	Crosswind float64 `json:"crosswind"`
}

// BoundsView mirrors the gameplay input limits.
type BoundsView struct {
	MinAngle     float64 `json:"minAngle"`
	MaxAngle     float64 `json:"maxAngle"`
	MinSpeed     float64 `json:"minSpeed"`
	MaxSpeed     float64 `json:"maxSpeed"`
	MaxWind      float64 `json:"maxWind"`
	MaxCrosswind float64 `json:"maxCrosswind"`
}

// ChallengeView compares one result with a historical event.
type ChallengeView struct {
	Mode              string  `json:"mode"`
	Unit              string  `json:"unit"`
	Value             float64 `json:"value"`
	Target            float64 `json:"target"`
	WorldRecord       float64 `json:"worldRecord"`
	Beaten            bool    `json:"beaten"`
	WorldRecordBeaten bool    `json:"worldRecordBeaten"`
}

// FlightView is the settled summary shown on the result screen and during
// playback. Samples stay in the bridge's binary buffer; the scene reads them
// with the token issued for this flight.
type FlightView struct {
	ID                string        `json:"id"`
	PlaneID           string        `json:"planeId"`
	PlaneName         string        `json:"planeName"`
	PaperID           string        `json:"paperId"`
	PaperName         string        `json:"paperName"`
	GSM               float64       `json:"gsm"`
	Grade             string        `json:"grade"`
	GradeName         string        `json:"gradeName"`
	Angle             float64       `json:"angle"`
	Speed             float64       `json:"speed"`
	Wind              float64       `json:"wind"`
	Crosswind         float64       `json:"crosswind"`
	Distance          float64       `json:"distance"`
	Duration          float64       `json:"duration"`
	Height            float64       `json:"height"`
	Drift             float64       `json:"drift"`
	Landed            bool          `json:"landed"`
	SampleCount       int           `json:"sampleCount"`
	RequestDigest     string        `json:"requestDigest"`
	GeometryDigest    string        `json:"geometryDigest"`
	ChallengeDistance ChallengeView `json:"challengeDistance"`
	ChallengeDuration ChallengeView `json:"challengeDuration"`
	Aero              model.Aero    `json:"aero"`
}

// HistorySummary is one row of the history screen (newest first).
type HistorySummary struct {
	ID        string  `json:"id"`
	CreatedAt string  `json:"createdAt"`
	PlaneID   string  `json:"planeId"`
	PlaneName string  `json:"planeName"`
	PaperID   string  `json:"paperId"`
	PaperName string  `json:"paperName"`
	GSM       float64 `json:"gsm"`
	Grade     string  `json:"grade"`
	GradeName string  `json:"gradeName"`
	Distance  float64 `json:"distance"`
	Duration  float64 `json:"duration"`
	Height    float64 `json:"height"`
	Drift     float64 `json:"drift"`
	Landed    bool    `json:"landed"`
}

// DraftView reports the resumable workshop draft.
type DraftView struct {
	Exists     bool    `json:"exists"`
	Comparable bool    `json:"comparable"`
	PlaneID    string  `json:"planeId,omitempty"`
	PlaneName  string  `json:"planeName,omitempty"`
	PaperID    string  `json:"paperId,omitempty"`
	GSM        float64 `json:"gsm,omitempty"`
	Grade      string  `json:"grade,omitempty"`
	Step       int     `json:"step"`
	TotalSteps int     `json:"totalSteps"`
}

// StateView is the complete presentation snapshot for the scene.
type StateView struct {
	Screen            string                      `json:"screen"`
	PlaneID           string                      `json:"planeId"`
	PlaneName         string                      `json:"planeName"`
	PlaneStepCount    int                         `json:"planeStepCount"`
	PaperID           string                      `json:"paperId"`
	PaperName         string                      `json:"paperName"`
	PaperWidth        float64                     `json:"paperWidth"`
	PaperHeight       float64                     `json:"paperHeight"`
	GSM               float64                     `json:"gsm"`
	Grade             string                      `json:"grade"`
	GradeName         string                      `json:"gradeName"`
	GradeHint         string                      `json:"gradeHint"`
	Material          MaterialView                `json:"material"`
	Step              int                         `json:"step"`
	TotalSteps        int                         `json:"totalSteps"`
	HasPrev           bool                        `json:"hasPrev"`
	HasNext           bool                        `json:"hasNext"`
	FoldComplete      bool                        `json:"foldComplete"`
	CurrentStep       *StepView                   `json:"currentStep,omitempty"`
	Adjustments       map[string]CreaseAdjustment `json:"adjustments,omitempty"`
	Throw             ThrowView                   `json:"throw"`
	Bounds            BoundsView                  `json:"bounds"`
	LastFlight        *FlightView                 `json:"lastFlight,omitempty"`
	History           []HistorySummary            `json:"history"`
	HistoryArchived   []string                    `json:"historyArchived,omitempty"`
	Draft             DraftView                   `json:"draft"`
	Notice            string                      `json:"notice,omitempty"`
	NoticeTone        string                      `json:"noticeTone,omitempty"`
	FoldEngineVersion int                         `json:"foldEngineVersion"`
	FlightModelVer    int                         `json:"flightModelVersion"`
}

// FlightOutcome carries a newly active flight's binary-bound samples to the
// platform adapter (the scene only ever reads them through the kernel token).
type FlightOutcome struct {
	ID             string
	View           FlightView
	Samples        []model.Sample
	RequestDigest  string
	GeometryDigest string
}

// Outcome is the result of one Action.
type Outcome struct {
	State          StateView
	ActiveFlightID string
	Flight         *FlightOutcome // non-nil when new samples become active
	Dirty          bool           // storage changed and should be persisted
}

// historyEnvelope is the frozen on-disk history schema (v1, generation tagged).
type historyEnvelope struct {
	Version            int             `json:"version"`
	FoldEngineVersion  int             `json:"foldEngineVersion"`
	FlightModelVersion int             `json:"flightModelVersion"`
	Records            []historyRecord `json:"records"`
}

type historyRecord struct {
	ID                 string         `json:"id"`
	CreatedAt          string         `json:"createdAt"`
	FoldEngineVersion  int            `json:"foldEngineVersion"`
	FlightModelVersion int            `json:"flightModelVersion"`
	PlaneID            string         `json:"planeId"`
	PlaneName          string         `json:"planeName"`
	PaperID            string         `json:"paperId"`
	PaperName          string         `json:"paperName"`
	GSM                float64        `json:"gsm"`
	Grade              string         `json:"grade"`
	GradeName          string         `json:"gradeName"`
	Angle              float64        `json:"angle"`
	Speed              float64        `json:"speed"`
	Wind               float64        `json:"wind"`
	Crosswind          float64        `json:"crosswind"`
	Distance           float64        `json:"distance"`
	Duration           float64        `json:"duration"`
	Height             float64        `json:"height"`
	Drift              float64        `json:"drift"`
	Landed             bool           `json:"landed"`
	RequestDigest      string         `json:"requestDigest"`
	GeometryDigest     string         `json:"geometryDigest"`
	Aero               model.Aero     `json:"aero"`
	Samples            []model.Sample `json:"samples"`
}

// Session is the pure desktop state machine.
type Session struct {
	store *game.MemStorage
	now   func() time.Time
	seq   uint64

	index       fold.PlaneIndex
	screen      string
	planeID     string
	paperID     string
	gsm         float64
	grade       string
	step        int
	steps       []fold.FoldStep
	totalSteps  int
	adjustments fold.Adjustments
	draftHist   draft.History

	angle, speed, wind, crosswind float64
	tokens                        *app.TokenSource
	appState                      app.State
	snapshot                      app.ThrowSnapshot

	lastFlight     *flightRecord
	history        []historyRecord
	archived       []string
	historyCorrupt bool

	notice      string
	noticeTone  string
	draftExists bool
	draftView   draft.WorkshopDraft
	draftInfo   *draft.DecodeInfo
}

// flightRecord is the in-memory active flight (newest first entry candidate).
type flightRecord struct {
	ID             string
	CreatedAt      string
	PlaneID        string
	PlaneName      string
	PaperID        string
	PaperName      string
	GSM            float64
	Grade          string
	GradeName      string
	Angle          float64
	Speed          float64
	Wind           float64
	Crosswind      float64
	Distance       float64
	Duration       float64
	Height         float64
	Drift          float64
	Landed         bool
	RequestDigest  string
	GeometryDigest string
	Aero           model.Aero
	Samples        []model.Sample
	Settled        bool
}

// NewSession builds a fresh session over a storage snapshot. initStorage may
// be nil. The controller reads only current-generation keys; archived keys
// are reported and left untouched.
func NewSession(initStorage *game.MemStorage) *Session {
	if initStorage == nil {
		initStorage = game.NewMemStorage()
	}
	s := &Session{
		store:     initStorage,
		now:       func() time.Time { return time.Now().UTC() },
		screen:    ScreenHome,
		planeID:   "dart",
		paperID:   "a4",
		gsm:       80,
		grade:     string(paper.GradeCopy),
		angle:     20,
		speed:     12,
		draftHist: draft.CreateHistory(),
		tokens:    app.NewTokenSource(),
	}
	s.appState = app.State{Machine: app.NewMachine(), Session: app.NewSession(), Tokens: s.tokens}
	if idx, err := fold.LoadPlaneIndex(); err == nil {
		s.index = idx
		s.loadSteps()
	}
	s.loadHistory()
	s.loadDraft()
	if s.historyCorrupt {
		s.setNotice("历史记录文件损坏或版本不符，已忽略损坏内容（原数据未改动）", "warn")
	} else if len(s.archived) > 0 {
		s.setNotice("发现旧版本飞行记录，已只读保留，不混入当前历史", "warn")
	}
	return s
}

// SetClock injects a deterministic clock for tests.
func (s *Session) SetClock(now func() time.Time) { s.now = now }

// StorageSnapshot returns the read-only key/value snapshot for persistence.
func (s *Session) StorageSnapshot() map[string]string {
	out := map[string]string{}
	for _, k := range s.store.Keys() {
		out[k] = s.store.Get(k)
	}
	return out
}

func (s *Session) planeName(id string) string {
	for _, p := range s.index.Planes {
		if p.ID == id {
			return p.Name
		}
	}
	return id
}

func (s *Session) planeInfo(id string) (fold.PlaneInfo, bool) {
	for _, p := range s.index.Planes {
		if p.ID == id {
			return p, true
		}
	}
	return fold.PlaneInfo{}, false
}

func (s *Session) paperInfo(id string) (paperdata.Paper, bool) { return paperdata.PaperByID(id) }

func (s *Session) gradeInfo(id string) (paper.Grade, bool) {
	g, err := paper.PaperGrade(paper.GradeID(id))
	return g, err == nil
}

func (s *Session) sheet() fold.Sheet {
	p, _ := s.paperInfo(s.paperID)
	return fold.Sheet{Width: p.Width, Height: p.Height}
}

func (s *Session) loadSteps() {
	steps, err := fold.LoadPlaneSteps(s.planeID)
	if err != nil {
		s.steps = nil
		s.totalSteps = 0
		return
	}
	s.steps = steps
	s.totalSteps = len(steps)
}

func (s *Session) currentAdjustmentsJSON() map[string]CreaseAdjustment {
	if len(s.adjustments) == 0 {
		return nil
	}
	out := make(map[string]CreaseAdjustment, len(s.adjustments))
	for k, o := range s.adjustments {
		out[k] = CreaseAdjustment{AX: o.AX, AY: o.AY, BX: o.BX, BY: o.BY}
	}
	return out
}

// --- storage: history ------------------------------------------------------

func historyCurrentKey() string {
	return game.TaggedKey(HistoryBaseKey, game.CurrentTags())
}

func historyCandidateKeys() []string {
	return []string{
		historyCurrentKey(),
		game.TaggedKey(HistoryBaseKey, game.NextTags()),
		HistoryBaseKey,
		game.TaggedKey(HistoryBaseKey, game.VersionTags{FoldEngine: 5, FlightModel: 6}),
	}
}

func (s *Session) loadHistory() {
	key := historyCurrentKey()
	s.archived = nil
	seen := map[string]bool{}
	for _, k := range historyCandidateKeys() {
		if k == key || seen[k] {
			continue
		}
		seen[k] = true
		if s.store.Get(k) != "" {
			s.archived = append(s.archived, k)
		}
	}
	raw := s.store.Get(key)
	if raw == "" {
		return
	}
	if len(raw) > historyMaxBytes {
		s.historyCorrupt = true
		return
	}
	var env historyEnvelope
	if err := json.Unmarshal([]byte(raw), &env); err != nil ||
		env.Version != HistoryVersion ||
		env.FoldEngineVersion != game.CurrentFoldEngineVersion ||
		env.FlightModelVersion != game.CurrentFlightModelVersion {
		s.historyCorrupt = true
		return
	}
	out := make([]historyRecord, 0, len(env.Records))
	for _, rec := range env.Records {
		if !s.validHistoryRecord(rec) {
			s.historyCorrupt = true
			continue
		}
		out = append(out, rec)
		if len(out) >= HistoryLimit {
			break
		}
	}
	s.history = out
}

func (s *Session) validHistoryRecord(rec historyRecord) bool {
	if rec.ID == "" || rec.PlaneID == "" || rec.PaperID == "" || rec.Grade == "" {
		return false
	}
	if _, ok := s.planeInfo(rec.PlaneID); !ok {
		return false
	}
	if _, ok := s.paperInfo(rec.PaperID); !ok {
		return false
	}
	if _, ok := s.gradeInfo(rec.Grade); !ok {
		return false
	}
	if !game.ValidGSM(rec.GSM) {
		return false
	}
	if rec.FoldEngineVersion != game.CurrentFoldEngineVersion || rec.FlightModelVersion != game.CurrentFlightModelVersion {
		return false
	}
	for _, v := range []float64{rec.Angle, rec.Speed, rec.Wind, rec.Crosswind,
		rec.Distance, rec.Duration, rec.Height, rec.Drift} {
		if !game.Finite(v) {
			return false
		}
	}
	if rec.Angle < MinAngle || rec.Angle > MaxAngle || rec.Speed < MinSpeed || rec.Speed > MaxSpeed ||
		rec.Wind < -MaxWind || rec.Wind > MaxWind || rec.Crosswind < -MaxCrosswind || rec.Crosswind > MaxCrosswind {
		return false
	}
	if len(rec.Samples) == 0 || len(rec.Samples) > 20000 {
		return false
	}
	for _, sm := range rec.Samples {
		for _, v := range []float64{sm.T, sm.X, sm.Y, sm.Z, sm.Pitch, sm.Psi, sm.Phi,
			sm.VX, sm.VY, sm.VZ, sm.Alpha, sm.Beta, sm.AirSpeed, sm.Q, sm.CL, sm.CD, sm.AX, sm.AY, sm.AZ} {
			if !game.Finite(v) {
				return false
			}
		}
	}
	return true
}

func (s *Session) saveHistory() error {
	env := historyEnvelope{
		Version:            HistoryVersion,
		FoldEngineVersion:  game.CurrentFoldEngineVersion,
		FlightModelVersion: game.CurrentFlightModelVersion,
		Records:            s.history,
	}
	raw, err := json.Marshal(env)
	if err != nil {
		return err
	}
	res := game.WriteCurrent(s.store, historyCurrentKey(), historyCandidateKeys(), string(raw))
	if res.Err != nil {
		return res.Err
	}
	s.historyCorrupt = false
	return nil
}

func summaryOf(rec historyRecord) HistorySummary {
	return HistorySummary{
		ID: rec.ID, CreatedAt: rec.CreatedAt,
		PlaneID: rec.PlaneID, PlaneName: rec.PlaneName,
		PaperID: rec.PaperID, PaperName: rec.PaperName,
		GSM: rec.GSM, Grade: rec.Grade, GradeName: rec.GradeName,
		Distance: rec.Distance, Duration: rec.Duration, Height: rec.Height, Drift: rec.Drift, Landed: rec.Landed,
	}
}

// --- storage: draft --------------------------------------------------------

func (s *Session) loadDraft() {
	s.draftExists = false
	_, d, info, ok := draft.LoadFrom(s.store)
	if !ok || info == nil || info.Invalid || !info.Archive.Comparable {
		s.draftInfo = info
		return
	}
	s.draftExists = true
	s.draftView = d
	s.draftInfo = info
}

func (s *Session) saveDraft() error {
	d := draft.WorkshopDraft{
		Paper: s.paperID, Gsm: s.gsm, Grade: s.grade, Plane: s.planeID,
		Angle: s.angle, Speed: s.speed, Challenge: "distance",
		ManualMode: false, History: s.draftHist,
	}
	res := draft.Save(s.store, d)
	if res.Err != nil {
		return res.Err
	}
	s.draftExists = true
	s.draftView = d
	s.draftInfo = &draft.DecodeInfo{Archive: game.ArchiveInfo{Readable: true, Comparable: true, HasTags: true,
		Tags: game.VersionTags{FoldEngine: game.CurrentFoldEngineVersion, FlightModel: game.CurrentFlightModelVersion}}}
	return nil
}

func (s *Session) cursorSnapshot() draft.Snapshot {
	edits := map[string]draft.Edit{}
	for k, o := range s.adjustments {
		edits[k] = draft.Edit{Score: 1, Offset: &draft.Offset{AX: o.AX, AY: o.AY, BX: o.BX, BY: o.BY}}
	}
	// Edits at or after the completed step are dropped so the snapshot stays valid.
	for k := range edits {
		var step, sub int
		if _, err := fmt.Sscanf(k, "%d:%d", &step, &sub); err != nil || step >= s.step {
			delete(edits, k)
		}
	}
	return draft.Snapshot{Step: s.step, SubOp: 0, Edits: edits}
}

// --- kernel calls ----------------------------------------------------------

func (s *Session) resolveState() (fold.FoldState, []fold.FoldStep, error) {
	steps, err := fold.LoadPlaneSteps(s.planeID)
	if err != nil {
		return fold.FoldState{}, nil, err
	}
	if len(s.adjustments) > 0 {
		steps = fold.AdjustProgram(steps, s.adjustments)
	}
	state, err := fold.Replay(s.sheet(), len(steps), steps)
	if err != nil {
		return fold.FoldState{}, nil, err
	}
	return state, steps, nil
}

func (s *Session) runFlight() (*flightRecord, error) {
	state, _, err := s.resolveState()
	if err != nil {
		return nil, err
	}
	shapeKeep, err := paper.ShapeKeepForGrade(paper.GradeID(s.grade))
	if err != nil {
		return nil, err
	}
	launch := model.Throw{Angle: s.angle, Speed: s.speed, Wind: s.wind, Crosswind: s.crosswind}
	req := flight.Request{
		Geometry: state, GSM: s.gsm, ShapeKeep: shapeKeep, Throw: launch, Model: aero.ModelLegacyV7,
	}
	prepared, err := flight.Prepare(req)
	if err != nil {
		return nil, err
	}
	out, err := flight.Run(prepared)
	if err != nil {
		return nil, err
	}
	// Freeze the throw through the shared app snapshot/token contract; a late
	// settlement can only match this snapshot's session/throw tokens.
	nextState, snap := app.FreezeThrow(s.appState, launch, s.planeID, false)
	if !snap.Matches(nextState.Tokens.SessionID(), nextState.Tokens.CurrentThrow()) {
		return nil, fmt.Errorf("冻结投掷快照失败")
	}
	s.appState = nextState
	s.snapshot = snap
	s.seq++
	now := s.now().UTC()
	planeName := s.planeName(s.planeID)
	pp, _ := s.paperInfo(s.paperID)
	gradeName := s.grade
	if g, ok := s.gradeInfo(s.grade); ok {
		gradeName = g.Name
	}
	rec := &flightRecord{
		ID:        fmt.Sprintf("h%d-%d", s.seq, now.UnixNano()),
		CreatedAt: now.Format(time.RFC3339),
		PlaneID:   s.planeID, PlaneName: planeName,
		PaperID: s.paperID, PaperName: pp.Name,
		GSM: s.gsm, Grade: s.grade, GradeName: gradeName,
		Angle: s.angle, Speed: s.speed, Wind: s.wind, Crosswind: s.crosswind,
		Distance: out.Distance, Duration: out.Duration, Height: out.Height, Drift: out.Drift, Landed: out.Landed,
		RequestDigest:  req.Digest(),
		GeometryDigest: godot.StateDigest(state),
		Aero:           prepared.Aero,
		Samples:        append([]model.Sample(nil), out.Samples...),
		Settled:        false,
	}
	return rec, nil
}

func challengeView(mode challenge.Mode, distance, duration float64) ChallengeView {
	res := challenge.ChallengeResult(mode, distance, duration)
	return ChallengeView{
		Mode: string(mode), Unit: res.Unit, Value: res.Value, Target: res.Target, WorldRecord: res.WorldRecord,
		Beaten: res.Beaten, WorldRecordBeaten: res.WorldRecordBeaten,
	}
}

func (s *Session) flightView(rec *flightRecord) *FlightView {
	if rec == nil {
		return nil
	}
	return &FlightView{
		ID: rec.ID, PlaneID: rec.PlaneID, PlaneName: rec.PlaneName,
		PaperID: rec.PaperID, PaperName: rec.PaperName, GSM: rec.GSM, Grade: rec.Grade, GradeName: rec.GradeName,
		Angle: rec.Angle, Speed: rec.Speed, Wind: rec.Wind, Crosswind: rec.Crosswind,
		Distance: rec.Distance, Duration: rec.Duration, Height: rec.Height, Drift: rec.Drift, Landed: rec.Landed,
		SampleCount: len(rec.Samples), RequestDigest: rec.RequestDigest, GeometryDigest: rec.GeometryDigest,
		ChallengeDistance: challengeView(challenge.ModeDistance, rec.Distance, rec.Duration),
		ChallengeDuration: challengeView(challenge.ModeDuration, rec.Distance, rec.Duration),
		Aero:              rec.Aero,
	}
}

func recordToFlight(rec historyRecord) *flightRecord {
	return &flightRecord{
		ID: rec.ID, CreatedAt: rec.CreatedAt,
		PlaneID: rec.PlaneID, PlaneName: rec.PlaneName,
		PaperID: rec.PaperID, PaperName: rec.PaperName,
		GSM: rec.GSM, Grade: rec.Grade, GradeName: rec.GradeName,
		Angle: rec.Angle, Speed: rec.Speed, Wind: rec.Wind, Crosswind: rec.Crosswind,
		Distance: rec.Distance, Duration: rec.Duration, Height: rec.Height, Drift: rec.Drift, Landed: rec.Landed,
		RequestDigest: rec.RequestDigest, GeometryDigest: rec.GeometryDigest, Aero: rec.Aero,
		Samples: rec.Samples, Settled: true,
	}
}

func flightToRecord(rec *flightRecord) historyRecord {
	return historyRecord{
		ID: rec.ID, CreatedAt: rec.CreatedAt,
		FoldEngineVersion: game.CurrentFoldEngineVersion, FlightModelVersion: game.CurrentFlightModelVersion,
		PlaneID: rec.PlaneID, PlaneName: rec.PlaneName,
		PaperID: rec.PaperID, PaperName: rec.PaperName,
		GSM: rec.GSM, Grade: rec.Grade, GradeName: rec.GradeName,
		Angle: rec.Angle, Speed: rec.Speed, Wind: rec.Wind, Crosswind: rec.Crosswind,
		Distance: rec.Distance, Duration: rec.Duration, Height: rec.Height, Drift: rec.Drift, Landed: rec.Landed,
		RequestDigest: rec.RequestDigest, GeometryDigest: rec.GeometryDigest,
		Aero: rec.Aero, Samples: rec.Samples,
	}
}

// cancelToken invalidates outstanding throws when leaving a flight unsettled,
// mirroring abandonFlight.
func (s *Session) cancelToken() {
	s.tokens = app.NewTokenSource()
	s.appState = app.State{Machine: app.NewMachine(), Session: app.NewSession(), Tokens: s.tokens}
	s.snapshot = app.ThrowSnapshot{}
}

// --- view ------------------------------------------------------------------

func (s *Session) view() StateView {
	sh := s.sheet()
	planeName := s.planeName(s.planeID)
	pp, _ := s.paperInfo(s.paperID)
	gradeName := s.grade
	gradeHint := ""
	if g, ok := s.gradeInfo(s.grade); ok {
		gradeName = g.Name
		gradeHint = g.Hint
	}
	mat := MaterialView{}
	if prof, err := paper.NewMaterialProfile(paper.GradeID(s.grade), s.gsm); err == nil {
		mat = MaterialView{
			ThicknessUm:  prof.Thickness * 1e6,
			BendingMdMnM: prof.BendingStiffnessMD * 1e3,
			BendingCdMnM: prof.BendingStiffnessCD * 1e3,
			Anisotropy:   prof.Anisotropy,
			MinRadiusMm:  prof.MinFoldRadius * 1e3,
			CrispnessPct: prof.CreaseCrispness * 100,
			BulkDensity:  prof.BulkDensity,
		}
	}
	v := StateView{
		Screen:  s.screen,
		PlaneID: s.planeID, PlaneName: planeName, PlaneStepCount: s.totalSteps,
		PaperID: s.paperID, PaperName: pp.Name, PaperWidth: pp.Width, PaperHeight: pp.Height,
		GSM: s.gsm, Grade: s.grade, GradeName: gradeName, GradeHint: gradeHint, Material: mat,
		Step: s.step, TotalSteps: s.totalSteps,
		HasPrev: s.step > 0, HasNext: s.step < s.totalSteps, FoldComplete: s.totalSteps > 0 && s.step == s.totalSteps,
		Adjustments:     s.currentAdjustmentsJSON(),
		Throw:           ThrowView{Angle: s.angle, Speed: s.speed, Wind: s.wind, Crosswind: s.crosswind},
		Bounds:          BoundsView{MinAngle: MinAngle, MaxAngle: MaxAngle, MinSpeed: MinSpeed, MaxSpeed: MaxSpeed, MaxWind: MaxWind, MaxCrosswind: MaxCrosswind},
		History:         make([]HistorySummary, 0, len(s.history)),
		HistoryArchived: s.archived,
		Draft: DraftView{
			Exists: s.draftExists, Comparable: s.draftExists,
			PlaneID: s.draftView.Plane, PlaneName: s.planeName(s.draftView.Plane),
			PaperID: s.draftView.Paper, GSM: s.draftView.Gsm, Grade: s.draftView.Grade,
			Step: s.draftView.History.Cursor.Step, TotalSteps: s.draftTotalSteps(s.draftView.Plane),
		},
		Notice: s.notice, NoticeTone: s.noticeTone,
		FoldEngineVersion: game.CurrentFoldEngineVersion, FlightModelVer: game.CurrentFlightModelVersion,
	}
	if s.step >= 0 && s.step < len(s.steps) {
		st := s.steps[s.step]
		opCount := 1
		kind := st.Kind
		if len(st.Operations) > 0 {
			opCount = len(st.Operations)
			if kind == "" {
				kind = st.Operations[0].Kind
			}
		}
		sv := &StepView{
			Index: s.step, Title: st.Title, Description: st.Description,
			Kind: kind, Unfold: st.Unfold, OpCount: opCount,
		}
		if a, b, err := fold.Line(st.FoldBoundary, s.sheet()); err == nil && sh.Width > 0 && sh.Height > 0 {
			sv.HasLine = true
			sv.LineA = [2]float64{a.X / sh.Width, a.Y / sh.Height}
			sv.LineB = [2]float64{b.X / sh.Width, b.Y / sh.Height}
		}
		v.CurrentStep = sv
	}
	if s.lastFlight != nil {
		v.LastFlight = s.flightView(s.lastFlight)
	}
	for _, rec := range s.history {
		v.History = append(v.History, summaryOf(rec))
	}
	return v
}

func (s *Session) draftTotalSteps(planeID string) int {
	if steps, err := fold.LoadPlaneSteps(planeID); err == nil {
		return len(steps)
	}
	return 0
}

func (s *Session) setNotice(text, tone string) {
	s.notice = text
	s.noticeTone = tone
}

func (s *Session) clearNotice() { s.notice = ""; s.noticeTone = "" }

// --- action validation -----------------------------------------------------

func (a Action) only(allowed ...string) error {
	allowedSet := map[string]bool{}
	for _, k := range allowed {
		allowedSet[k] = true
	}
	check := func(name string, present bool) error {
		if present && !allowedSet[name] {
			return fmt.Errorf("动作 %q 不接受字段 %q", a.Type, name)
		}
		return nil
	}
	if err := check("planeId", a.PlaneID != ""); err != nil {
		return err
	}
	if err := check("paperId", a.PaperID != ""); err != nil {
		return err
	}
	if err := check("gsm", a.GSM != nil); err != nil {
		return err
	}
	if err := check("grade", a.Grade != ""); err != nil {
		return err
	}
	if err := check("step", a.Step != nil); err != nil {
		return err
	}
	if err := check("angle", a.Angle != nil); err != nil {
		return err
	}
	if err := check("speed", a.Speed != nil); err != nil {
		return err
	}
	if err := check("wind", a.Wind != nil); err != nil {
		return err
	}
	if err := check("crosswind", a.Crosswind != nil); err != nil {
		return err
	}
	if err := check("id", a.ID != ""); err != nil {
		return err
	}
	return nil
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

// ValidateThrow enforces the shared gameplay bounds and returns a message.
func ValidateThrow(t ThrowView) error {
	if !finite(t.Angle) || !finite(t.Speed) || !finite(t.Wind) || !finite(t.Crosswind) {
		return fmt.Errorf("投掷参数必须是有限数")
	}
	if t.Angle < MinAngle || t.Angle > MaxAngle {
		return fmt.Errorf("投掷角度必须在 %g–%g° 内", MinAngle, MaxAngle)
	}
	if t.Speed < MinSpeed || t.Speed > MaxSpeed {
		return fmt.Errorf("投掷力度必须在 %g–%g m/s 内", MinSpeed, MaxSpeed)
	}
	if t.Wind < -MaxWind || t.Wind > MaxWind {
		return fmt.Errorf("风速必须在 ±%g m/s 内", MaxWind)
	}
	if t.Crosswind < -MaxCrosswind || t.Crosswind > MaxCrosswind {
		return fmt.Errorf("侧风必须在 ±%g m/s 内", MaxCrosswind)
	}
	return nil
}

// Act applies one action and returns the new view plus any newly active
// flight samples. On error the session state is unchanged.
func (s *Session) Act(a Action) (Outcome, error) {
	s.clearNotice()
	prevScreen := s.screen
	prevFlight := s.lastFlight
	out := Outcome{}
	var err error
	dirty := false

	switch a.Type {
	case "open_plane":
		if err = a.only("planeId"); err != nil {
			break
		}
		info, ok := s.planeInfo(a.PlaneID)
		if !ok {
			err = fmt.Errorf("未知机型: %q", a.PlaneID)
			break
		}
		s.planeID = info.ID
		s.loadSteps()
		s.step = 0
		s.adjustments = nil
		s.draftHist = draft.CreateHistory()
		s.screen = ScreenPaper
		s.lastFlight = nil
		s.cancelToken()
	case "select_paper":
		if err = a.only("paperId", "gsm", "grade"); err != nil {
			break
		}
		if s.screen != ScreenPaper {
			err = fmt.Errorf("只能在选纸界面更换纸张")
			break
		}
		paperID := s.paperID
		if a.PaperID != "" {
			paperID = a.PaperID
		}
		if _, ok := s.paperInfo(paperID); !ok {
			err = fmt.Errorf("未知纸张规格: %q", paperID)
			break
		}
		gsm := s.gsm
		if a.GSM != nil {
			gsm = *a.GSM
		}
		if !game.ValidGSM(gsm) {
			err = fmt.Errorf("纸张克重仅支持 70/80/100 gsm: %v", gsm)
			break
		}
		grade := s.grade
		if a.Grade != "" {
			grade = a.Grade
		}
		if _, ok := s.gradeInfo(grade); !ok {
			err = fmt.Errorf("未知纸张材质: %q", grade)
			break
		}
		s.paperID, s.gsm, s.grade = paperID, gsm, grade
	case "begin_fold":
		if err = a.only(); err != nil {
			break
		}
		if _, ok := s.planeInfo(s.planeID); !ok || s.totalSteps == 0 {
			err = fmt.Errorf("未选择有效机型")
			break
		}
		s.screen = ScreenFold
		s.step = 0
		s.adjustments = nil
		s.draftHist = draft.CreateHistory()
		s.lastFlight = nil
		s.cancelToken()
		if err = s.saveDraft(); err == nil {
			dirty = true
		}
	case "resume_draft":
		if err = a.only(); err != nil {
			break
		}
		_, d, info, ok := draft.LoadFrom(s.store)
		if !ok || info == nil || info.Invalid || !info.Archive.Comparable {
			err = fmt.Errorf("没有可恢复的当前版本草稿")
			break
		}
		if _, ok := s.planeInfo(d.Plane); !ok {
			err = fmt.Errorf("草稿机型未知: %q", d.Plane)
			break
		}
		if _, ok := s.paperInfo(d.Paper); !ok {
			err = fmt.Errorf("草稿纸张未知: %q", d.Paper)
			break
		}
		if _, ok := s.gradeInfo(d.Grade); !ok || !game.ValidGSM(d.Gsm) {
			err = fmt.Errorf("草稿材质/克重无效")
			break
		}
		s.planeID, s.paperID, s.gsm, s.grade = d.Plane, d.Paper, d.Gsm, d.Grade
		s.angle, s.speed = d.Angle, d.Speed
		s.loadSteps()
		s.draftHist = d.History
		s.adjustments = draft.SnapshotAdjustments(d.History.Cursor)
		s.step = d.History.Cursor.Step
		if s.step < 0 || s.step > s.totalSteps {
			err = fmt.Errorf("草稿步数越界")
			break
		}
		s.screen = ScreenFold
		s.lastFlight = nil
		s.cancelToken()
		s.setNotice("已恢复上次折叠进度", "info")
	case "fold_next":
		if err = a.only(); err != nil {
			break
		}
		if s.screen != ScreenFold {
			err = fmt.Errorf("当前不在折纸界面")
			break
		}
		if s.step >= s.totalSteps {
			err = fmt.Errorf("已完成全部折序")
			break
		}
		s.advanceFold(s.step + 1)
		if err = s.saveDraft(); err == nil {
			dirty = true
		}
	case "fold_prev":
		if err = a.only(); err != nil {
			break
		}
		if s.screen != ScreenFold {
			err = fmt.Errorf("当前不在折纸界面")
			break
		}
		if s.step <= 0 {
			err = fmt.Errorf("已在第一步")
			break
		}
		s.advanceFold(s.step - 1)
		if err = s.saveDraft(); err == nil {
			dirty = true
		}
	case "fold_step":
		if err = a.only("step"); err != nil {
			break
		}
		if s.screen != ScreenFold {
			err = fmt.Errorf("当前不在折纸界面")
			break
		}
		if a.Step == nil || *a.Step < 0 || *a.Step > s.totalSteps {
			err = fmt.Errorf("折序步数越界")
			break
		}
		if *a.Step != s.step {
			s.advanceFold(*a.Step)
			if err = s.saveDraft(); err == nil {
				dirty = true
			}
		}
	case "fold_reset":
		if err = a.only(); err != nil {
			break
		}
		if s.screen != ScreenFold {
			err = fmt.Errorf("当前不在折纸界面")
			break
		}
		s.advanceFold(0)
		s.adjustments = nil
		if err = s.saveDraft(); err == nil {
			dirty = true
		}
		s.setNotice("已重置折序并更新草稿", "info")
	case "to_launch":
		if err = a.only(); err != nil {
			break
		}
		if s.screen != ScreenFold || s.step != s.totalSteps {
			err = fmt.Errorf("完成全部折序后才能进入发射台")
			break
		}
		s.screen = ScreenLaunch
	case "set_throw":
		if err = a.only("angle", "speed", "wind", "crosswind"); err != nil {
			break
		}
		if s.screen != ScreenLaunch {
			err = fmt.Errorf("只能在发射台调整投掷参数")
			break
		}
		t := ThrowView{Angle: s.angle, Speed: s.speed, Wind: s.wind, Crosswind: s.crosswind}
		if a.Angle != nil {
			t.Angle = *a.Angle
		}
		if a.Speed != nil {
			t.Speed = *a.Speed
		}
		if a.Wind != nil {
			t.Wind = *a.Wind
		}
		if a.Crosswind != nil {
			t.Crosswind = *a.Crosswind
		}
		if err = ValidateThrow(t); err != nil {
			break
		}
		s.angle, s.speed, s.wind, s.crosswind = t.Angle, t.Speed, t.Wind, t.Crosswind
	case "throw":
		if err = a.only(); err != nil {
			break
		}
		if s.screen != ScreenLaunch {
			err = fmt.Errorf("只能在发射台投掷")
			break
		}
		if s.step != s.totalSteps || s.totalSteps == 0 {
			err = fmt.Errorf("请先完成全部折序")
			break
		}
		if err = ValidateThrow(ThrowView{Angle: s.angle, Speed: s.speed, Wind: s.wind, Crosswind: s.crosswind}); err != nil {
			break
		}
		var rec *flightRecord
		rec, err = s.runFlight()
		if err != nil {
			break
		}
		s.lastFlight = rec
		s.screen = ScreenFlight
	case "settle":
		if err = a.only(); err != nil {
			break
		}
		if s.screen != ScreenFlight || s.lastFlight == nil {
			err = fmt.Errorf("没有可结算的飞行")
			break
		}
		if !s.lastFlight.Settled {
			// Only the frozen snapshot's throw may settle; a stale token is rejected.
			if fn, bound := s.lastFlight, s.snapshot.Matches(s.appState.Tokens.SessionID(), s.snapshot.ThrowID); !bound || fn.PlaneID != s.snapshot.PlaneID {
				err = fmt.Errorf("投掷快照已失效，不能结算")
				break
			}
			s.lastFlight.Settled = true
			rec := flightToRecord(s.lastFlight)
			s.history = append([]historyRecord{rec}, s.history...)
			if len(s.history) > HistoryLimit {
				s.history = s.history[:HistoryLimit]
			}
			if err = s.saveHistory(); err != nil {
				break
			}
			dirty = true
			s.setNotice("已记录本次飞行", "info")
		}
		s.screen = ScreenResult
	case "replay_last":
		if err = a.only(); err != nil {
			break
		}
		if (s.screen != ScreenResult && s.screen != ScreenFlight) || s.lastFlight == nil {
			err = fmt.Errorf("没有可重播的飞行")
			break
		}
		s.screen = ScreenFlight
	case "cancel_flight":
		if err = a.only(); err != nil {
			break
		}
		if s.screen != ScreenFlight && s.screen != ScreenResult {
			err = fmt.Errorf("当前没有进行中的飞行")
			break
		}
		if s.lastFlight != nil && !s.lastFlight.Settled {
			s.cancelToken()
		}
		s.lastFlight = nil
		s.screen = ScreenLaunch
		s.setNotice("已取消本次飞行", "info")
	case "play_again":
		if err = a.only(); err != nil {
			break
		}
		if s.screen != ScreenResult {
			err = fmt.Errorf("只能在结算界面回到发射台")
			break
		}
		s.lastFlight = nil
		s.cancelToken()
		s.screen = ScreenLaunch
	case "back_to_fold":
		if err = a.only(); err != nil {
			break
		}
		if s.screen != ScreenLaunch && s.screen != ScreenFold {
			err = fmt.Errorf("当前不能返回折纸界面")
			break
		}
		s.lastFlight = nil
		s.cancelToken()
		s.screen = ScreenFold
	case "back_to_paper":
		if err = a.only(); err != nil {
			break
		}
		if s.screen != ScreenFold && s.screen != ScreenPaper && s.screen != ScreenLaunch {
			err = fmt.Errorf("当前不能返回选纸界面")
			break
		}
		if s.lastFlight != nil && !s.lastFlight.Settled {
			s.cancelToken()
		}
		s.lastFlight = nil
		s.step = 0
		s.adjustments = nil
		s.screen = ScreenPaper
	case "back_home":
		if err = a.only(); err != nil {
			break
		}
		if s.lastFlight != nil && !s.lastFlight.Settled {
			s.cancelToken()
		}
		s.lastFlight = nil
		s.screen = ScreenHome
	case "open_history":
		if err = a.only(); err != nil {
			break
		}
		if s.lastFlight != nil && !s.lastFlight.Settled {
			s.cancelToken()
		}
		s.lastFlight = nil
		s.screen = ScreenHistory
	case "replay_history":
		if err = a.only("id"); err != nil {
			break
		}
		if a.ID == "" {
			err = fmt.Errorf("缺少历史记录 ID")
			break
		}
		var found *historyRecord
		for i := range s.history {
			if s.history[i].ID == a.ID {
				found = &s.history[i]
				break
			}
		}
		if found == nil {
			err = fmt.Errorf("历史记录不存在: %q", a.ID)
			break
		}
		s.planeID, s.paperID, s.gsm, s.grade = found.PlaneID, found.PaperID, found.GSM, found.Grade
		s.angle, s.speed, s.wind, s.crosswind = found.Angle, found.Speed, found.Wind, found.Crosswind
		s.loadSteps()
		s.step = s.totalSteps
		s.adjustments = nil
		s.lastFlight = recordToFlight(*found)
		s.screen = ScreenFlight
		s.setNotice("正在重播历史记录", "info")
	case "discard_draft":
		if err = a.only(); err != nil {
			break
		}
		res := draft.Delete(s.store)
		if res.Err != nil {
			err = res.Err
			break
		}
		s.draftExists = false
		s.draftView = draft.WorkshopDraft{}
		s.draftHist = draft.CreateHistory()
		if s.screen == ScreenFold {
			s.step = 0
			s.adjustments = nil
		}
		dirty = true
		s.setNotice("已清除草稿", "info")
	case "clear_history":
		if err = a.only(); err != nil {
			break
		}
		res := game.DeleteCurrent(s.store, historyCurrentKey(), historyCandidateKeys())
		if res.Err != nil {
			err = res.Err
			break
		}
		s.history = nil
		s.historyCorrupt = false
		dirty = true
		s.setNotice("已清空当前版本飞行历史", "info")
	default:
		err = fmt.Errorf("未知动作: %q", a.Type)
	}
	if err != nil {
		// Roll back any partial mutation by restoring the previous view screen/active flight.
		s.screen = prevScreen
		s.lastFlight = prevFlight
		return Outcome{State: s.view()}, err
	}
	s.loadDraftQuiet()
	out.State = s.view()
	out.Dirty = dirty
	// Emit samples once when a new flight becomes active (throw or history
	// replay); settle/replay_last keep the same flight token.
	if (a.Type == "throw" || a.Type == "replay_history") && s.lastFlight != nil {
		out.Flight = &FlightOutcome{
			ID: s.lastFlight.ID, View: *s.flightView(s.lastFlight),
			Samples:       append([]model.Sample(nil), s.lastFlight.Samples...),
			RequestDigest: s.lastFlight.RequestDigest, GeometryDigest: s.lastFlight.GeometryDigest,
		}
	}
	// The active samples live only while the flight/result screens show this
	// flight; leaving clears ActiveFlightID so the bridge drops the buffer.
	if (s.screen == ScreenFlight || s.screen == ScreenResult) && s.lastFlight != nil {
		out.ActiveFlightID = s.lastFlight.ID
	} else {
		out.ActiveFlightID = ""
	}
	// History loading corruption notice (once per session until cleared).
	if s.historyCorrupt && s.notice == "" {
		out.State.Notice = "历史记录文件损坏或版本不符，已忽略损坏内容（原数据未改动）"
		out.State.NoticeTone = "warn"
	} else if len(s.archived) > 0 && s.notice == "" {
		out.State.Notice = "发现旧版本飞行记录，已只读保留，不混入当前历史"
		out.State.NoticeTone = "warn"
	}
	return out, nil
}

func (s *Session) loadDraftQuiet() {
	_, d, info, ok := draft.LoadFrom(s.store)
	if !ok || info == nil || info.Invalid || !info.Archive.Comparable {
		s.draftExists = false
		return
	}
	s.draftExists = true
	s.draftView = d
}

// advanceFold moves the fold cursor, dropping adjustments at or beyond the
// destination and keeping the draft history consistent.
func (s *Session) advanceFold(target int) {
	if target < s.step {
		for k := range s.adjustments {
			var step, sub int
			if _, err := fmt.Sscanf(k, "%d:%d", &step, &sub); err != nil || step >= target {
				delete(s.adjustments, k)
			}
		}
	}
	s.step = target
	next := draft.Snapshot{Step: target, SubOp: 0, Edits: map[string]draft.Edit{}}
	for k, o := range s.adjustments {
		next.Edits[k] = draft.Edit{Score: 1, Offset: &draft.Offset{AX: o.AX, AY: o.AY, BX: o.BX, BY: o.BY}}
	}
	s.draftHist = draft.PushHistory(s.draftHist, draft.SnapshotAt(s.draftHist.Cursor, next, nil))
	if s.draftHist.Cursor.Edits == nil {
		s.draftHist.Cursor.Edits = map[string]draft.Edit{}
	}
}

// GeometryForScene returns the fold request fields the scene needs to call
// the bridge's fold_state/fold_mesh: plane, paper, completed step and current
// adjustments. It is a helper for adapters and tests.
func (s *Session) geometryDigestHex() string {
	state, _, err := s.resolveState()
	if err != nil {
		return ""
	}
	raw, _ := json.Marshal(state)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// View returns the current presentation snapshot (used by adapters and tests).
func (s *Session) View() StateView { return s.view() }
