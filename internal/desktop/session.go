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
	"strconv"
	"strings"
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
	"foldfly/internal/strictjson"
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
	ScreenDaily   = "daily"
)

// Gameplay input bounds shared with the web sliders and internal/game.
const (
	MinAngle     = 0.0
	MaxAngle     = 75.0
	MinSpeed     = 6.0
	MaxSpeed     = 28.0
	MaxWind      = 4.0
	MaxCrosswind = 4.0

	HistoryBaseKey       = "foldfly-flight-history-v1"
	HistoryVersion       = 2
	HistoryLegacyVersion = 1
	FrozenInputsVersion  = 1
	HistoryLimit         = 20
	historyMaxBytes      = 8 << 20
	MaxHistoryDuration   = 600.0
	MaxHistoryDistance   = 1000.0
	MaxHistoryHeight     = 1000.0
)

// Action is one scene intent. Fields irrelevant to the action kind must be
// zero (the contract validates this), so a typo cannot silently piggyback on
// another action.
type Action struct {
	Type      string            `json:"type"`
	PlaneID   string            `json:"planeId,omitempty"`
	PaperID   string            `json:"paperId,omitempty"`
	GSM       *float64          `json:"gsm,omitempty"`
	Grade     string            `json:"grade,omitempty"`
	Step      *int              `json:"step,omitempty"`
	Angle     *float64          `json:"angle,omitempty"`
	Speed     *float64          `json:"speed,omitempty"`
	Wind      *float64          `json:"wind,omitempty"`
	Crosswind *float64          `json:"crosswind,omitempty"`
	Trim      *paper.TrimConfig `json:"trim,omitempty"`
	DragStart *[2]float64       `json:"dragStart,omitempty"`
	DragEnd   *[2]float64       `json:"dragEnd,omitempty"`
	ID        string            `json:"id,omitempty"`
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
	SubOp       int        `json:"subOp"`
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
	// Replayable is true only for current-generation v2 records carrying
	// verified frozen inputs; legacy/quarantined rows are read-only evidence.
	Replayable bool   `json:"replayable"`
	Legacy     bool   `json:"legacy,omitempty"`
	Invalid    bool   `json:"invalid,omitempty"`
	Reason     string `json:"reason,omitempty"`
	// Daily challenge metadata (stage 4 P1): origin date/event/score of the
	// frozen daily run that produced this record. Never used to re-score.
	DailyDate    string  `json:"dailyDate,omitempty"`
	DailyEvent   string  `json:"dailyEvent,omitempty"`
	DailyScore   float64 `json:"dailyScore,omitempty"`
	DailyNewBest bool    `json:"dailyNewBest,omitempty"`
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

// TargetView describes the interactive drag target for the current cursor
// (the next fold sub-operation): where to grab, where to land, the crease and
// moving polygons (sheet metres) plus the human hint from the Go engine.
type TargetView struct {
	Step         int            `json:"step"`
	SubOp        int            `json:"subOp"`
	OpCount      int            `json:"opCount"`
	Kind         string         `json:"kind"`
	Hint         string         `json:"hint"`
	IsUnfold     bool           `json:"isUnfold"`
	IsFlip       bool           `json:"isFlip"`
	IsWingOpen   bool           `json:"isWingOpen"`
	GrabPoint    [2]float64     `json:"grabPoint"`
	TargetPoint  [2]float64     `json:"targetPoint"`
	GrabRadius   float64        `json:"grabRadius"`
	SnapDistance float64        `json:"snapDistance"`
	CreaseA      [2]float64     `json:"creaseA"`
	CreaseB      [2]float64     `json:"creaseB"`
	Moving       []fold.Polygon `json:"moving"`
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
	SubOp             int                         `json:"subOp"`
	TotalSteps        int                         `json:"totalSteps"`
	HasPrev           bool                        `json:"hasPrev"`
	HasNext           bool                        `json:"hasNext"`
	CanUndo           bool                        `json:"canUndo"`
	CanRedo           bool                        `json:"canRedo"`
	FoldComplete      bool                        `json:"foldComplete"`
	CurrentStep       *StepView                   `json:"currentStep,omitempty"`
	Target            *TargetView                 `json:"target,omitempty"`
	Adjustments       map[string]CreaseAdjustment `json:"adjustments,omitempty"`
	Throw             ThrowView                   `json:"throw"`
	Trim              paper.TrimConfig            `json:"trim"`
	Bounds            BoundsView                  `json:"bounds"`
	LastFlight        *FlightView                 `json:"lastFlight,omitempty"`
	History           []HistorySummary            `json:"history"`
	HistoryArchived   []string                    `json:"historyArchived,omitempty"`
	Draft             DraftView                   `json:"draft"`
	DailyOffer        *DailyOfferView             `json:"dailyOffer,omitempty"`
	DailyRun          *DailyRunView               `json:"dailyRun,omitempty"`
	Notice            string                      `json:"notice,omitempty"`
	NoticeTone        string                      `json:"noticeTone,omitempty"`
	FoldEngineVersion int                         `json:"foldEngineVersion"`
	FlightModelVer    int                         `json:"flightModelVersion"`
}

// MeshRequest is the frozen folded geometry of an active flight in the same
// shape the bridge's fold_mesh contract consumes. It lets the scene request
// the exact mesh for a replayed flight instead of reusing a cached payload
// from another plane/paper/adjustment set.
type MeshRequest struct {
	PlaneID     string                      `json:"planeId"`
	PaperID     string                      `json:"paperId"`
	Adjustments map[string]CreaseAdjustment `json:"adjustments,omitempty"`
}

// FlightOutcome carries a newly active flight's binary-bound samples to the
// platform adapter (the scene only ever reads them through the kernel token).
type FlightOutcome struct {
	ID             string
	View           FlightView
	Samples        []model.Sample
	RequestDigest  string
	GeometryDigest string
	MeshReq        MeshRequest
}

// PersistOutcome is the structured persistence result crossing
// Store → Session → GDExtension bridge → UI. Callers must branch on Status /
// OK / Published / Confirmed / NeedsRecovery / Frozen, never on Error text.
type PersistOutcome struct {
	Status        string `json:"status"` // saved | failed | unconfirmed | frozen | read_only | recovered
	OK            bool   `json:"ok"`
	Published     bool   `json:"published"`
	MainChanged   bool   `json:"main_changed"`
	Confirmed     bool   `json:"confirmed"`
	NeedsRecovery bool   `json:"needs_recovery,omitempty"`
	Frozen        bool   `json:"frozen,omitempty"`
	Recovered     bool   `json:"recovered,omitempty"`
	Warning       string `json:"warning,omitempty"`
	Notice        string `json:"notice,omitempty"`
	Error         string `json:"error,omitempty"`
	MainSHA256    string `json:"main_sha256,omitempty"`
	BackupSHA256  string `json:"backup_sha256,omitempty"`
	EntriesDigest string `json:"entries_digest,omitempty"`
	// RecoveredEntries is the entries map actually reloaded from disk by the
	// recover callback (bridge-local; never serialized to the UI). Session
	// re-hashes it to confirm it matches the frozen expected digest.
	RecoveredEntries map[string]string `json:"-"`
}

// PersistFunc commits the session storage snapshot. It must return a
// structured outcome describing whether the save was published and confirmed.
type PersistFunc func(map[string]string) PersistOutcome

// RecoverFunc reloads the persisted main and verifies its digest against the
// unconfirmed publish. It must never write or rotate files.
type RecoverFunc func() PersistOutcome

// Outcome is the result of one Action.
type Outcome struct {
	State          StateView
	ActiveFlightID string
	Flight         *FlightOutcome // non-nil when new samples become active
	Dirty          bool           // storage changed and should be persisted
	// Persist carries the structured result when persistence was attempted
	// (or remains frozen from an unconfirmed publish). PersistFrozen reports
	// whether the session is currently write-frozen until reload verification.
	Persist       PersistOutcome
	PersistFrozen bool
	// Fold drag result (fold_drag): accepted commits one sub-operation; a
	// rejected gesture leaves the state unchanged with a hint.
	DragAccepted bool
	DragRejected bool
	DragStatus   string
	DragProgress float64
	DragMessage  string
}

// historyEnvelope is the v2 on-disk history schema (generation tagged). v2
// records carry frozen inputs (adjustments/trim/model/versions/digests) so a
// replay can regenerate and verify the exact geometry. Legacy v1 records and
// damaged records are kept as raw evidence in legacyRecords/quarantinedRecords
// and carried forward on every save instead of being silently dropped.
type historyEnvelope struct {
	Version            int                 `json:"version"`
	FoldEngineVersion  int                 `json:"foldEngineVersion"`
	FlightModelVersion int                 `json:"flightModelVersion"`
	Records            []historyRecord     `json:"records"`
	LegacyRecords      []json.RawMessage   `json:"legacyRecords,omitempty"`
	QuarantinedRecords []quarantinedRecord `json:"quarantinedRecords,omitempty"`
}

type rawHistoryEnvelope struct {
	Version            int                 `json:"version"`
	FoldEngineVersion  int                 `json:"foldEngineVersion"`
	FlightModelVersion int                 `json:"flightModelVersion"`
	Records            []json.RawMessage   `json:"records"`
	LegacyRecords      []json.RawMessage   `json:"legacyRecords"`
	QuarantinedRecords []quarantinedRecord `json:"quarantinedRecords"`
}

type quarantinedRecord struct {
	Reason  string          `json:"reason"`
	Raw     json.RawMessage `json:"raw,omitempty"`
	RawText string          `json:"rawText,omitempty"`
}

type historyRecord struct {
	ID                  string                      `json:"id"`
	CreatedAt           string                      `json:"createdAt"`
	FoldEngineVersion   int                         `json:"foldEngineVersion"`
	FlightModelVersion  int                         `json:"flightModelVersion"`
	FrozenInputsVersion int                         `json:"frozenInputsVersion"`
	Model               string                      `json:"model"`
	PlaneID             string                      `json:"planeId"`
	PlaneName           string                      `json:"planeName"`
	PaperID             string                      `json:"paperId"`
	PaperName           string                      `json:"paperName"`
	GSM                 float64                     `json:"gsm"`
	Grade               string                      `json:"grade"`
	GradeName           string                      `json:"gradeName"`
	Adjustments         map[string]CreaseAdjustment `json:"adjustments,omitempty"`
	Trim                paper.TrimConfig            `json:"trim"`
	Angle               float64                     `json:"angle"`
	Speed               float64                     `json:"speed"`
	Wind                float64                     `json:"wind"`
	Crosswind           float64                     `json:"crosswind"`
	Distance            float64                     `json:"distance"`
	Duration            float64                     `json:"duration"`
	Height              float64                     `json:"height"`
	Drift               float64                     `json:"drift"`
	Landed              bool                        `json:"landed"`
	RequestDigest       string                      `json:"requestDigest"`
	GeometryDigest      string                      `json:"geometryDigest"`
	SamplesDigest       string                      `json:"samplesDigest"`
	Aero                model.Aero                  `json:"aero"`
	Samples             []model.Sample              `json:"samples"`
	// Frozen daily challenge origin (optional; absent on free-flight records).
	DailyDate         string  `json:"dailyDate,omitempty"`
	DailyEvent        string  `json:"dailyEvent,omitempty"`
	DailyRulesVersion int     `json:"dailyRulesVersion,omitempty"`
	DailyScore        float64 `json:"dailyScore,omitempty"`
	DailyNewBest      bool    `json:"dailyNewBest,omitempty"`
}

// legacyHistoryRecord mirrors the stage-2 v1 record fields used for read-only
// summary display (never reconstructable).
type legacyHistoryRecord struct {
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
	subOp       int
	steps       []fold.FoldStep
	totalSteps  int
	adjustments fold.Adjustments
	draftHist   draft.History

	angle, speed, wind, crosswind float64
	tokens                        *app.TokenSource
	appState                      app.State
	snapshot                      app.ThrowSnapshot

	trim paper.TrimConfig

	lastFlight      *flightRecord
	history         []historyRecord
	legacyRaw       []json.RawMessage
	legacyViews     []HistorySummary
	quarantined     []quarantinedRecord
	quarantineViews []HistorySummary
	archived        []string
	historyCorrupt  bool
	indexFailed     bool
	persist         PersistFunc
	recoverFn       RecoverFunc
	acceptFn        RecoverFunc
	restoreFn       RecoverFunc
	persistFrozen   bool
	persistInfo     PersistOutcome
	persistExpected string
	daily           *dailyRun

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
	Adjustments    map[string]CreaseAdjustment
	Trim           paper.TrimConfig
	Model          string
	RequestDigest  string
	GeometryDigest string
	SamplesDigest  string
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
	indexOK := false
	if idx, err := fold.LoadPlaneIndex(); err == nil {
		s.index = idx
		s.loadSteps()
		indexOK = true
	}
	if indexOK {
		s.loadHistory()
	} else {
		// Never quarantine/overwrite valid history just because the embedded
		// plane index failed to load; keep raw history bytes untouched.
		s.indexFailed = true
		s.setNotice("内置机型索引加载失败，历史记录保持原始只读，禁止覆盖", "warn")
	}
	s.loadDraft()
	if s.historyCorrupt {
		s.setNotice("发现旧版或损坏的历史记录，已隔离只读保留原始数据，不混入当前历史且不可回放", "warn")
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
	seenKeys := map[string]bool{}
	for _, k := range historyCandidateKeys() {
		if k == key || seenKeys[k] {
			continue
		}
		seenKeys[k] = true
		if s.store.Get(k) != "" {
			s.archived = append(s.archived, k)
		}
	}
	raw := s.store.Get(key)
	if raw == "" {
		return
	}
	if len(raw) > historyMaxBytes {
		s.quarantineWholeHistory(raw, "历史记录文件过大")
		return
	}
	if hasDuplicateTopLevelKeys(raw) {
		s.quarantineWholeHistory(raw, "历史记录顶层存在重复键")
		return
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &top); err != nil || top == nil {
		s.quarantineWholeHistory(raw, "历史记录 JSON 损坏")
		return
	}
	var env rawHistoryEnvelope
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		s.quarantineWholeHistory(raw, "历史记录结构损坏")
		return
	}
	if env.FoldEngineVersion != game.CurrentFoldEngineVersion || env.FlightModelVersion != game.CurrentFlightModelVersion {
		s.quarantineWholeHistory(raw, fmt.Sprintf("历史记录世代不符（f%d-a%d，当前 f%d-a%d）",
			env.FoldEngineVersion, env.FlightModelVersion,
			game.CurrentFoldEngineVersion, game.CurrentFlightModelVersion))
		return
	}
	switch env.Version {
	case HistoryLegacyVersion:
		// Stage-2 v1 records have no frozen inputs: keep raw read-only evidence.
		for _, rawRec := range env.Records {
			s.addLegacyRaw(rawRec)
		}
		s.historyCorrupt = true
	case HistoryVersion:
		for _, rawRec := range env.LegacyRecords {
			s.addLegacyRaw(rawRec)
		}
		for _, q := range env.QuarantinedRecords {
			s.addQuarantined(q)
		}
		seenID := map[string]bool{}
		var prevTime time.Time
		havePrev := false
		for _, rawRec := range env.Records {
			if len(s.history) >= HistoryLimit {
				s.addQuarantinedRaw(rawRec, "超出最近 20 条上限，原样隔离保留")
				continue
			}
			var rec historyRecord
			if err := strictjson.DecodeWithLimits(string(rawRec), &rec, 4<<20, 32); err != nil {
				s.addQuarantinedRaw(rawRec, "记录格式无效: "+err.Error())
				continue
			}
			if err := s.validateHistoryRecord(rec, seenID, &prevTime, &havePrev); err != nil {
				s.addQuarantinedRaw(rawRec, err.Error())
				continue
			}
			seenID[rec.ID] = true
			if t, perr := time.Parse(time.RFC3339Nano, rec.CreatedAt); perr == nil {
				prevTime = t.UTC()
				havePrev = true
			}
			s.history = append(s.history, rec)
		}
		s.historyCorrupt = s.historyCorrupt || len(s.legacyRaw) > 0 || len(s.quarantined) > 0
	default:
		s.quarantineWholeHistory(raw, fmt.Sprintf("不支持的历史记录版本 %d，原样只读保留", env.Version))
	}
}

// hasDuplicateTopLevelKeys detects duplicate keys in the root JSON object
// without rejecting valid legacy/quarantined nested payloads that may contain
// null tokens or older schemas.
func hasDuplicateTopLevelKeys(raw string) bool {
	dec := json.NewDecoder(strings.NewReader(raw))
	tok, err := dec.Token()
	if err != nil {
		return false
	}
	d, ok := tok.(json.Delim)
	if !ok || d != '{' {
		return false
	}
	seen := map[string]struct{}{}
	for dec.More() {
		ktok, err := dec.Token()
		if err != nil {
			return false
		}
		key, ok := ktok.(string)
		if !ok {
			return false
		}
		canonKey := strings.ToLower(key)
		if _, dup := seen[canonKey]; dup {
			return true
		}
		seen[canonKey] = struct{}{}
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			return false
		}
	}
	return false
}

func (s *Session) quarantineWholeHistory(raw, reason string) {
	s.addQuarantinedRaw(json.RawMessage(raw), reason)
	s.historyCorrupt = true
}

func (s *Session) addLegacyRaw(raw json.RawMessage) {
	if len(raw) == 0 {
		return
	}
	rawCopy := append(json.RawMessage(nil), raw...)
	s.legacyRaw = append(s.legacyRaw, rawCopy)
	view := HistorySummary{
		ID:         fmt.Sprintf("legacy-%d", len(s.legacyViews)),
		Legacy:     true,
		Replayable: false,
		Reason:     "旧版只读记录：缺少冻结折痕/调校输入，无法可信重建几何",
	}
	var lr legacyHistoryRecord
	if err := json.Unmarshal(rawCopy, &lr); err == nil {
		if lr.ID != "" {
			view.ID = "legacy-" + lr.ID
		}
		view.CreatedAt = lr.CreatedAt
		view.PlaneID, view.PlaneName = lr.PlaneID, lr.PlaneName
		view.PaperID, view.PaperName = lr.PaperID, lr.PaperName
		view.GSM, view.Grade, view.GradeName = lr.GSM, lr.Grade, lr.GradeName
		view.Distance, view.Duration, view.Height, view.Drift, view.Landed = lr.Distance, lr.Duration, lr.Height, lr.Drift, lr.Landed
	} else {
		view.PlaneName = "旧版记录（无法解析摘要）"
	}
	if view.PlaneName == "" {
		view.PlaneName = "旧版记录"
	}
	s.legacyViews = append(s.legacyViews, view)
	s.historyCorrupt = true
}

func (s *Session) addQuarantined(q quarantinedRecord) {
	if len(q.Raw) > 0 && !json.Valid(q.Raw) {
		q.RawText = string(q.Raw)
		q.Raw = nil
	}
	if len(q.Raw) == 0 && q.RawText == "" {
		return
	}
	s.quarantined = append(s.quarantined, q)
	reason := q.Reason
	if reason == "" {
		reason = "损坏记录"
	}
	s.quarantineViews = append(s.quarantineViews, HistorySummary{
		ID:         fmt.Sprintf("quarantined-%d", len(s.quarantineViews)),
		PlaneName:  "隔离记录（只读保留原始数据）",
		Invalid:    true,
		Replayable: false,
		Reason:     reason,
	})
	s.historyCorrupt = true
}

func (s *Session) addQuarantinedRaw(raw json.RawMessage, reason string) {
	if len(raw) == 0 {
		s.addQuarantined(quarantinedRecord{Reason: reason, RawText: ""})
		return
	}
	if json.Valid(raw) {
		s.addQuarantined(quarantinedRecord{Reason: reason, Raw: append(json.RawMessage(nil), raw...)})
	} else {
		s.addQuarantined(quarantinedRecord{Reason: reason, RawText: string(raw)})
	}
}

func isHex64(v string) bool {
	if len(v) != 64 {
		return false
	}
	_, err := hex.DecodeString(v)
	return err == nil
}

func validateHistoryAdjustments(planeID string, adj map[string]CreaseAdjustment) error {
	if len(adj) == 0 {
		return nil
	}
	steps, err := fold.LoadPlaneSteps(planeID)
	if err != nil {
		return err
	}
	for key, o := range adj {
		parts := strings.Split(key, ":")
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" || strings.HasPrefix(parts[0], "+") || strings.HasPrefix(parts[1], "+") {
			return fmt.Errorf("折痕偏移键 %q 无效", key)
		}
		stepIdx, err1 := strconv.Atoi(parts[0])
		subOp, err2 := strconv.Atoi(parts[1])
		if err1 != nil || err2 != nil || stepIdx < 0 || stepIdx >= len(steps) {
			return fmt.Errorf("折痕偏移 %q 步数越界", key)
		}
		if key != fmt.Sprintf("%d:%d", stepIdx, subOp) {
			return fmt.Errorf("折痕偏移键 %q 不是规范形式（应为 %d:%d）", key, stepIdx, subOp)
		}
		st := steps[stepIdx]
		opCount := 1
		if !st.Unfold && len(st.Operations) > 0 {
			opCount = len(st.Operations)
		}
		if subOp < 0 || subOp >= opCount {
			return fmt.Errorf("折痕偏移 %q 子操作越界", key)
		}
		for _, v := range []float64{o.AX, o.AY, o.BX, o.BY} {
			if !game.Finite(v) {
				return fmt.Errorf("折痕偏移 %q 含非有限值", key)
			}
			if math.Abs(v) > fold.MaxCreaseOffset+1e-12 {
				return fmt.Errorf("折痕偏移 %q 超出 ±%g 上限", key, fold.MaxCreaseOffset)
			}
		}
	}
	return nil
}

// validateHistoryRecord enforces every frozen-input and trajectory invariant on
// a v2 history record. Records failing validation are quarantined with their
// raw JSON preserved rather than silently dropped.
func (s *Session) validateHistoryRecord(rec historyRecord, seen map[string]bool, prev *time.Time, havePrev *bool) error {
	if rec.ID == "" || strings.ContainsAny(rec.ID, " \t\n\r") {
		return fmt.Errorf("记录 ID 无效")
	}
	if seen[rec.ID] {
		return fmt.Errorf("记录 ID 重复: %s", rec.ID)
	}
	created, err := time.Parse(time.RFC3339Nano, rec.CreatedAt)
	if err != nil {
		return fmt.Errorf("记录时间无效: %q", rec.CreatedAt)
	}
	created = created.UTC()
	if *havePrev && created.After(*prev) {
		return fmt.Errorf("历史时间序列非单调（新记录早于上一条）")
	}
	if rec.FoldEngineVersion != game.CurrentFoldEngineVersion || rec.FlightModelVersion != game.CurrentFlightModelVersion {
		return fmt.Errorf("记录世代不符")
	}
	if rec.FrozenInputsVersion != FrozenInputsVersion {
		return fmt.Errorf("记录缺少冻结输入（frozenInputsVersion=%d）", rec.FrozenInputsVersion)
	}
	if rec.Model != string(aero.ModelLegacyV7) {
		return fmt.Errorf("记录模型无效: %q", rec.Model)
	}
	if _, ok := s.planeInfo(rec.PlaneID); !ok {
		return fmt.Errorf("记录机型未知: %q", rec.PlaneID)
	}
	if _, ok := s.paperInfo(rec.PaperID); !ok {
		return fmt.Errorf("记录纸张规格未知: %q", rec.PaperID)
	}
	if _, ok := s.gradeInfo(rec.Grade); !ok {
		return fmt.Errorf("记录材质未知: %q", rec.Grade)
	}
	if !game.ValidGSM(rec.GSM) {
		return fmt.Errorf("记录克重无效: %v", rec.GSM)
	}
	if _, err := paper.ValidateTrim(rec.Trim); err != nil {
		return fmt.Errorf("记录调校无效: %w", err)
	}
	if err := validateHistoryAdjustments(rec.PlaneID, rec.Adjustments); err != nil {
		return err
	}
	for _, v := range []float64{rec.Angle, rec.Speed, rec.Wind, rec.Crosswind, rec.Distance, rec.Duration, rec.Height, rec.Drift} {
		if !game.Finite(v) {
			return fmt.Errorf("记录含非有限数值")
		}
	}
	if rec.Angle < MinAngle || rec.Angle > MaxAngle || rec.Speed < MinSpeed || rec.Speed > MaxSpeed ||
		rec.Wind < -MaxWind || rec.Wind > MaxWind || rec.Crosswind < -MaxCrosswind || rec.Crosswind > MaxCrosswind {
		return fmt.Errorf("记录投掷参数越界")
	}
	if derr := validateDailyRecordFields(rec); derr != nil {
		return derr
	}
	if rec.Duration <= 0 || rec.Duration > MaxHistoryDuration || rec.Distance < 0 || rec.Distance > MaxHistoryDistance ||
		rec.Height < 0 || rec.Height > MaxHistoryHeight || math.Abs(rec.Drift) > MaxHistoryDistance {
		return fmt.Errorf("记录成绩超出合理范围")
	}
	if !isHex64(rec.RequestDigest) || !isHex64(rec.GeometryDigest) || !isHex64(rec.SamplesDigest) {
		return fmt.Errorf("记录摘要格式无效")
	}
	if len(rec.Samples) == 0 || len(rec.Samples) > 20000 {
		return fmt.Errorf("记录样本数量无效: %d", len(rec.Samples))
	}
	const eps = 1e-6
	maxY := 0.0
	prevT := -1.0
	for i, sm := range rec.Samples {
		for _, v := range []float64{sm.T, sm.X, sm.Y, sm.Z, sm.Pitch, sm.Psi, sm.Phi,
			sm.VX, sm.VY, sm.VZ, sm.Alpha, sm.Beta, sm.AirSpeed, sm.Q, sm.CL, sm.CD, sm.AX, sm.AY, sm.AZ} {
			if !game.Finite(v) {
				return fmt.Errorf("样本 %d 含非有限值", i)
			}
		}
		if i > 0 && sm.T < prevT {
			return fmt.Errorf("样本时间非单调（第 %d 帧）", i)
		}
		prevT = sm.T
		if sm.Y > maxY {
			maxY = sm.Y
		}
	}
	first, last := rec.Samples[0], rec.Samples[len(rec.Samples)-1]
	if first.T != 0 || first.X != 0 || math.Abs(first.Y-1.5) > eps || first.Z != 0 {
		return fmt.Errorf("首帧不符合发射条件")
	}
	if math.Abs(last.T-rec.Duration) > eps || math.Abs(math.Hypot(last.X, last.Z)-rec.Distance) > eps ||
		math.Abs(last.Z-rec.Drift) > eps || math.Abs(maxY-rec.Height) > eps {
		return fmt.Errorf("样本末帧/峰值与摘要不一致")
	}
	if rec.Landed && math.Abs(last.Y) > eps {
		return fmt.Errorf("样本落地但末帧高度非零")
	}
	if !rec.Landed && last.Y < -eps {
		return fmt.Errorf("未落地样本末帧高度为负")
	}
	rawSamples, merr := json.Marshal(rec.Samples)
	if merr != nil {
		return fmt.Errorf("样本无法序列化: %w", merr)
	}
	sum := sha256.Sum256(rawSamples)
	if hex.EncodeToString(sum[:]) != rec.SamplesDigest {
		return fmt.Errorf("样本摘要不匹配（记录被修改或损坏）")
	}
	return nil
}

func (s *Session) saveHistory() error {
	if s.indexFailed {
		return fmt.Errorf("内置机型索引不可用，拒绝覆盖原始历史存档")
	}
	env := historyEnvelope{
		Version:            HistoryVersion,
		FoldEngineVersion:  game.CurrentFoldEngineVersion,
		FlightModelVersion: game.CurrentFlightModelVersion,
		Records:            s.history,
		LegacyRecords:      s.legacyRaw,
		QuarantinedRecords: s.quarantined,
	}
	raw, err := json.Marshal(env)
	if err != nil {
		return err
	}
	if len(raw) > historyMaxBytes {
		return fmt.Errorf("历史记录数据过大: %d 字节（上限 %d）", len(raw), historyMaxBytes)
	}
	res := game.WriteCurrent(s.store, historyCurrentKey(), historyCandidateKeys(), string(raw))
	if res.Err != nil {
		return res.Err
	}
	s.historyCorrupt = len(s.legacyRaw) > 0 || len(s.quarantined) > 0
	return nil
}

func summaryOf(rec historyRecord) HistorySummary {
	return HistorySummary{
		ID: rec.ID, CreatedAt: rec.CreatedAt,
		PlaneID: rec.PlaneID, PlaneName: rec.PlaneName,
		PaperID: rec.PaperID, PaperName: rec.PaperName,
		GSM: rec.GSM, Grade: rec.Grade, GradeName: rec.GradeName,
		Distance: rec.Distance, Duration: rec.Duration, Height: rec.Height, Drift: rec.Drift, Landed: rec.Landed,
		Replayable:   true,
		DailyDate:    rec.DailyDate,
		DailyEvent:   rec.DailyEvent,
		DailyScore:   rec.DailyScore,
		DailyNewBest: rec.DailyNewBest,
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

func (s *Session) opCountAt(stepIdx int) int {
	if stepIdx < 0 || stepIdx >= len(s.steps) {
		return 1
	}
	st := s.steps[stepIdx]
	if st.Unfold {
		return 1
	}
	if len(st.Operations) > 0 {
		return len(st.Operations)
	}
	return 1
}

func (s *Session) cursorNow() fold.Cursor {
	return fold.Cursor{Step: s.step, SubOp: s.subOp}
}

func (s *Session) isFoldComplete() bool {
	return s.totalSteps > 0 && s.step == s.totalSteps && s.subOp == 0
}

func draftCursorsEqual(a, b fold.Cursor) bool { return a.Step == b.Step && a.SubOp == b.SubOp }

func parseAdjustmentKey(key string) (int, int, bool) {
	parts := strings.Split(key, ":")
	if len(parts) != 2 {
		return 0, 0, false
	}
	step, err1 := strconv.Atoi(parts[0])
	sub, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return step, sub, true
}

// adjustmentBeforeCursor reports whether the crease op keyed step:subOp has
// already been folded at cursor (edits only exist for processed operations).
func adjustmentBeforeCursor(key string, cursor fold.Cursor) bool {
	step, sub, ok := parseAdjustmentKey(key)
	if !ok {
		return false
	}
	return step < cursor.Step || (step == cursor.Step && sub < cursor.SubOp)
}

// editsForCursor maps committed crease offsets to draft edits for ops already
// processed before cursor (validSnapshot requires edits strictly before cursor).
func (s *Session) editsForCursor(cursor fold.Cursor) map[string]draft.Edit {
	edits := map[string]draft.Edit{}
	for k, o := range s.adjustments {
		if !adjustmentBeforeCursor(k, cursor) {
			continue
		}
		oo := o
		edits[k] = draft.Edit{Score: 1, Offset: &draft.Offset{AX: oo.AX, AY: oo.AY, BX: oo.BX, BY: oo.BY}}
	}
	return edits
}

func (s *Session) snapshotForCursor(cursor fold.Cursor) draft.Snapshot {
	return draft.Snapshot{Step: cursor.Step, SubOp: cursor.SubOp, Edits: s.editsForCursor(cursor)}
}

func (s *Session) filterAdjustmentsBeforeCursor(cursor fold.Cursor) {
	for k := range s.adjustments {
		if !adjustmentBeforeCursor(k, cursor) {
			delete(s.adjustments, k)
		}
	}
	if len(s.adjustments) == 0 {
		s.adjustments = nil
	}
}

// moveCursorTo advances/moves the fold cursor, updating draft history (with an
// optional edit keyed at the previous cursor) and dropping stale offsets.
func (s *Session) moveCursorTo(target fold.Cursor, edit *draft.Edit) {
	prev := s.cursorNow()
	prevSnap := s.snapshotForCursor(prev)
	s.step, s.subOp = target.Step, target.SubOp
	s.filterAdjustmentsBeforeCursor(target)
	nextSnap := draft.Snapshot{Step: target.Step, SubOp: target.SubOp}
	s.draftHist = draft.PushHistory(s.draftHist, draft.SnapshotAt(prevSnap, nextSnap, edit))
	if s.draftHist.Cursor.Edits == nil {
		s.draftHist.Cursor.Edits = map[string]draft.Edit{}
	}
}

// undoOnce applies draft.UndoHistory; when the undo stack is empty it falls
// back to the precise previous sub-operation cursor (including the last sub-op
// of a multi-operation step) while keeping a redo entry.
func (s *Session) undoOnce() draft.History {
	cur := s.cursorNow()
	h := draft.UndoHistory(s.draftHist)
	if !draftCursorsEqual(fold.Cursor{Step: h.Cursor.Step, SubOp: h.Cursor.SubOp}, cur) {
		return h
	}
	// Fallback: compute exact previous cursor.
	var prev fold.Cursor
	switch {
	case cur.SubOp > 0:
		prev = fold.Cursor{Step: cur.Step, SubOp: cur.SubOp - 1}
	case cur.Step > 0:
		prev = fold.Cursor{Step: cur.Step - 1, SubOp: s.opCountAt(cur.Step-1) - 1}
	default:
		return h
	}
	curSnap := s.snapshotForCursor(cur)
	prevSnap := s.snapshotForCursor(prev)
	return draft.History{
		Cursor:    prevSnap,
		UndoStack: append([]draft.Snapshot{}, h.UndoStack...),
		RedoStack: append(append([]draft.Snapshot{}, h.RedoStack...), curSnap),
	}
}

func (s *Session) applyUndoHistory(h draft.History) {
	s.draftHist = h
	s.step, s.subOp = h.Cursor.Step, h.Cursor.SubOp
	s.adjustments = draft.SnapshotAdjustments(h.Cursor)
}

func (s *Session) cursorSnapshot() draft.Snapshot {
	return s.snapshotForCursor(s.cursorNow())
}

// adjustedProgram returns the embedded fold program with committed crease
// offsets applied (same program the web workshop uses for target resolution).
func (s *Session) adjustedProgram() ([]fold.FoldStep, error) {
	steps, err := fold.LoadPlaneSteps(s.planeID)
	if err != nil {
		return nil, err
	}
	if len(s.adjustments) > 0 {
		steps = fold.AdjustProgram(steps, s.adjustments)
	}
	return steps, nil
}

func (s *Session) resolveTarget() (*fold.InteractiveTarget, error) {
	if s.step < 0 || s.step >= len(s.steps) {
		return nil, nil
	}
	program, err := s.adjustedProgram()
	if err != nil {
		return nil, err
	}
	return fold.ResolveInteractiveTarget(s.sheet(), program, s.cursorNow())
}

func (s *Session) targetView() *TargetView {
	t, err := s.resolveTarget()
	if err != nil || t == nil {
		return nil
	}
	sh := s.sheet()
	tv := &TargetView{
		Step: t.Step, SubOp: t.SubOp, OpCount: t.SubOpCount, Kind: t.Kind, Hint: t.Hint,
		IsUnfold: t.IsUnfold, IsFlip: t.IsFlip, IsWingOpen: t.IsWingOpen,
		GrabPoint:   [2]float64{t.GrabPoint.X, t.GrabPoint.Y},
		TargetPoint: [2]float64{t.TargetPoint.X, t.TargetPoint.Y},
		GrabRadius:  t.GrabRadius, SnapDistance: t.SnapDistance,
	}
	if sh.Width > 0 && sh.Height > 0 {
		tv.CreaseA = [2]float64{t.CreaseA.X / sh.Width, t.CreaseA.Y / sh.Height}
		tv.CreaseB = [2]float64{t.CreaseB.X / sh.Width, t.CreaseB.Y / sh.Height}
	}
	for _, poly := range t.Moving {
		cp := make(fold.Polygon, len(poly))
		copy(cp, poly)
		tv.Moving = append(tv.Moving, cp)
	}
	return tv
}

// --- kernel calls ----------------------------------------------------------

func (s *Session) resolveState() (fold.FoldState, []fold.FoldStep, error) {
	steps, err := s.adjustedProgram()
	if err != nil {
		return fold.FoldState{}, nil, err
	}
	state, err := fold.Replay(s.sheet(), len(steps), steps)
	if err != nil {
		return fold.FoldState{}, nil, err
	}
	return state, steps, nil
}

func cloneAdjustmentsJSON(in map[string]CreaseAdjustment) map[string]CreaseAdjustment {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]CreaseAdjustment, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func foldAdjustmentsFromJSON(in map[string]CreaseAdjustment) fold.Adjustments {
	if len(in) == 0 {
		return nil
	}
	out := make(fold.Adjustments, len(in))
	for k, v := range in {
		out[k] = fold.CreaseOffset{AX: v.AX, AY: v.AY, BX: v.BX, BY: v.BY}
	}
	return out
}

func samplesDigestHex(samples []model.Sample) (string, error) {
	raw, err := json.Marshal(samples)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func (s *Session) meshRequest() MeshRequest {
	return MeshRequest{PlaneID: s.planeID, PaperID: s.paperID, Adjustments: s.currentAdjustmentsJSON()}
}

// simulateFrozen runs the authoritative kernel pipeline for explicit frozen
// inputs. It is shared by live throws and history reconstruction so both paths
// use identical geometry, trim and request-digest rules.
func simulateFrozen(planeID, paperID string, gsm float64, grade string, adjustments map[string]CreaseAdjustment, trim paper.TrimConfig, launch model.Throw) (*flight.Prepared, aero.Flight, string, string, error) {
	pp, ok := paperdata.PaperByID(paperID)
	if !ok {
		return nil, aero.Flight{}, "", "", fmt.Errorf("未知纸张规格: %q", paperID)
	}
	if _, gerr := paper.PaperGrade(paper.GradeID(grade)); gerr != nil {
		return nil, aero.Flight{}, "", "", fmt.Errorf("未知纸张材质: %q", grade)
	}
	steps, err := fold.LoadPlaneSteps(planeID)
	if err != nil {
		return nil, aero.Flight{}, "", "", err
	}
	if len(adjustments) > 0 {
		steps = fold.AdjustProgram(steps, foldAdjustmentsFromJSON(adjustments))
	}
	state, err := fold.Replay(fold.Sheet{Width: pp.Width, Height: pp.Height}, len(steps), steps)
	if err != nil {
		return nil, aero.Flight{}, "", "", err
	}
	shapeKeep, err := paper.ShapeKeepForGrade(paper.GradeID(grade))
	if err != nil {
		return nil, aero.Flight{}, "", "", err
	}
	req := flight.Request{
		Geometry: state, GSM: gsm, Trim: trim, ShapeKeep: shapeKeep,
		Throw: launch, Model: aero.ModelLegacyV7,
	}
	prepared, err := flight.Prepare(req)
	if err != nil {
		return nil, aero.Flight{}, "", "", err
	}
	out, err := flight.Run(prepared)
	if err != nil {
		return nil, aero.Flight{}, "", "", err
	}
	return &prepared, out, req.Digest(), godot.StateDigest(state), nil
}

func (s *Session) runFlight() (*flightRecord, error) {
	launch := model.Throw{Angle: s.angle, Speed: s.speed, Wind: s.wind, Crosswind: s.crosswind}
	prepared, out, digest, geomDigest, err := simulateFrozen(s.planeID, s.paperID, s.gsm, s.grade, s.currentAdjustmentsJSON(), s.trim, launch)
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
	// Keep the standalone token source synchronized with the frozen throw
	// snapshot so clone/restore and settlement verify the same live token.
	s.tokens = nextState.Tokens
	s.snapshot = snap
	s.seq++
	now := s.now().UTC()
	planeName := s.planeName(s.planeID)
	pp, _ := s.paperInfo(s.paperID)
	gradeName := s.grade
	if g, ok := s.gradeInfo(s.grade); ok {
		gradeName = g.Name
	}
	samples := append([]model.Sample(nil), out.Samples...)
	samplesDigest, err := samplesDigestHex(samples)
	if err != nil {
		return nil, err
	}
	rec := &flightRecord{
		ID:        fmt.Sprintf("h%d-%d", s.seq, now.UnixNano()),
		CreatedAt: now.Format(time.RFC3339Nano),
		PlaneID:   s.planeID, PlaneName: planeName,
		PaperID: s.paperID, PaperName: pp.Name,
		GSM: s.gsm, Grade: s.grade, GradeName: gradeName,
		Adjustments: cloneAdjustmentsJSON(s.currentAdjustmentsJSON()),
		Trim:        s.trim,
		Model:       string(aero.ModelLegacyV7),
		Angle:       s.angle, Speed: s.speed, Wind: s.wind, Crosswind: s.crosswind,
		Distance: out.Distance, Duration: out.Duration, Height: out.Height, Drift: out.Drift, Landed: out.Landed,
		RequestDigest:  digest,
		GeometryDigest: geomDigest,
		SamplesDigest:  samplesDigest,
		Aero:           prepared.Aero,
		Samples:        samples,
		Settled:        false,
	}
	_ = prepared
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
		Adjustments: cloneAdjustmentsJSON(rec.Adjustments),
		Trim:        rec.Trim,
		Model:       rec.Model,
		Angle:       rec.Angle, Speed: rec.Speed, Wind: rec.Wind, Crosswind: rec.Crosswind,
		Distance: rec.Distance, Duration: rec.Duration, Height: rec.Height, Drift: rec.Drift, Landed: rec.Landed,
		RequestDigest: rec.RequestDigest, GeometryDigest: rec.GeometryDigest, SamplesDigest: rec.SamplesDigest,
		Aero: rec.Aero, Samples: append([]model.Sample(nil), rec.Samples...), Settled: true,
	}
}

func flightToRecord(rec *flightRecord) historyRecord {
	modelID := rec.Model
	if modelID == "" {
		modelID = string(aero.ModelLegacyV7)
	}
	return historyRecord{
		ID: rec.ID, CreatedAt: rec.CreatedAt,
		FoldEngineVersion: game.CurrentFoldEngineVersion, FlightModelVersion: game.CurrentFlightModelVersion,
		FrozenInputsVersion: FrozenInputsVersion, Model: modelID,
		PlaneID: rec.PlaneID, PlaneName: rec.PlaneName,
		PaperID: rec.PaperID, PaperName: rec.PaperName,
		GSM: rec.GSM, Grade: rec.Grade, GradeName: rec.GradeName,
		Adjustments: cloneAdjustmentsJSON(rec.Adjustments), Trim: rec.Trim,
		Angle: rec.Angle, Speed: rec.Speed, Wind: rec.Wind, Crosswind: rec.Crosswind,
		Distance: rec.Distance, Duration: rec.Duration, Height: rec.Height, Drift: rec.Drift, Landed: rec.Landed,
		RequestDigest: rec.RequestDigest, GeometryDigest: rec.GeometryDigest, SamplesDigest: rec.SamplesDigest,
		Aero: rec.Aero, Samples: append([]model.Sample(nil), rec.Samples...),
	}
}

// replayFrozenRecord reconstructs a v2 history record from its frozen inputs,
// verifies the geometry digest, request digest, summary and sample digest
// against stored values, and returns a fresh authoritative flight record. Any
// mismatch refuses replay instead of faking geometry or reusing stale meshes.
func replayFrozenRecord(rec historyRecord) (*flightRecord, error) {
	if rec.FrozenInputsVersion != FrozenInputsVersion {
		return nil, fmt.Errorf("旧版记录缺少冻结输入，无法可信重建几何")
	}
	if err := validateHistoryAdjustments(rec.PlaneID, rec.Adjustments); err != nil {
		return nil, err
	}
	if _, err := paper.ValidateTrim(rec.Trim); err != nil {
		return nil, err
	}
	launch := model.Throw{Angle: rec.Angle, Speed: rec.Speed, Wind: rec.Wind, Crosswind: rec.Crosswind}
	prepared, out, digest, geomDigest, err := simulateFrozen(rec.PlaneID, rec.PaperID, rec.GSM, rec.Grade, rec.Adjustments, rec.Trim, launch)
	if err != nil {
		return nil, err
	}
	if geomDigest != rec.GeometryDigest {
		return nil, fmt.Errorf("几何摘要不匹配（记录 %s，重算 %s）", rec.GeometryDigest, geomDigest)
	}
	if digest != rec.RequestDigest {
		return nil, fmt.Errorf("请求摘要不匹配（记录 %s，重算 %s）", rec.RequestDigest, digest)
	}
	const tol = 1e-8
	if math.Abs(out.Distance-rec.Distance) > tol || math.Abs(out.Duration-rec.Duration) > tol ||
		math.Abs(out.Height-rec.Height) > tol || math.Abs(out.Drift-rec.Drift) > tol ||
		out.Landed != rec.Landed || len(out.Samples) != len(rec.Samples) {
		return nil, fmt.Errorf("重算轨迹与记录摘要不一致")
	}
	samplesDigest, err := samplesDigestHex(out.Samples)
	if err != nil {
		return nil, err
	}
	if samplesDigest != rec.SamplesDigest {
		return nil, fmt.Errorf("重算样本摘要不匹配（记录 %s，重算 %s）", rec.SamplesDigest, samplesDigest)
	}
	fresh := recordToFlight(rec)
	fresh.Distance, fresh.Duration, fresh.Height, fresh.Drift, fresh.Landed = out.Distance, out.Duration, out.Height, out.Drift, out.Landed
	fresh.RequestDigest, fresh.GeometryDigest, fresh.SamplesDigest = digest, geomDigest, samplesDigest
	fresh.Aero = prepared.Aero
	fresh.Samples = append([]model.Sample(nil), out.Samples...)
	fresh.Settled = true
	return fresh, nil
}

// ActiveFlightOutcome rebuilds the currently active flight outcome from the
// session's authoritative state (used by the bridge to re-emit real samples
// after a failed action invalidated its caches; never returns stale UI bytes).
func (s *Session) ActiveFlightOutcome() *FlightOutcome {
	if s.lastFlight == nil {
		return nil
	}
	return &FlightOutcome{
		ID: s.lastFlight.ID, View: *s.flightView(s.lastFlight),
		Samples:       append([]model.Sample(nil), s.lastFlight.Samples...),
		RequestDigest: s.lastFlight.RequestDigest, GeometryDigest: s.lastFlight.GeometryDigest,
		MeshReq: s.meshRequestForRecord(s.lastFlight),
	}
}

func (s *Session) meshRequestForRecord(rec *flightRecord) MeshRequest {
	if rec == nil {
		return s.meshRequest()
	}
	return MeshRequest{PlaneID: rec.PlaneID, PaperID: rec.PaperID, Adjustments: cloneAdjustmentsJSON(rec.Adjustments)}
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
	complete := s.isFoldComplete()
	v := StateView{
		Screen:  s.screen,
		PlaneID: s.planeID, PlaneName: planeName, PlaneStepCount: s.totalSteps,
		PaperID: s.paperID, PaperName: pp.Name, PaperWidth: pp.Width, PaperHeight: pp.Height,
		GSM: s.gsm, Grade: s.grade, GradeName: gradeName, GradeHint: gradeHint, Material: mat,
		Step: s.step, SubOp: s.subOp, TotalSteps: s.totalSteps,
		HasPrev: !(s.step == 0 && s.subOp == 0), HasNext: !complete,
		CanUndo: len(s.draftHist.UndoStack) > 0, CanRedo: len(s.draftHist.RedoStack) > 0,
		FoldComplete:    complete,
		Adjustments:     s.currentAdjustmentsJSON(),
		Throw:           ThrowView{Angle: s.angle, Speed: s.speed, Wind: s.wind, Crosswind: s.crosswind},
		Trim:            s.trim,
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
		DailyOffer: s.dailyOfferView(),
		DailyRun:   s.dailyRunView(),
	}
	target := s.targetView()
	v.Target = target
	if s.step >= 0 && s.step < len(s.steps) {
		st := s.steps[s.step]
		opCount := s.opCountAt(s.step)
		kind := st.Kind
		ops := st.Operations
		if len(ops) == 0 {
			opKind := st.FoldOperation.Kind
			if opKind != "" {
				kind = opKind
			}
		} else {
			sub := s.subOp
			if sub < 0 {
				sub = 0
			}
			if sub >= len(ops) {
				sub = len(ops) - 1
			}
			if ops[sub].Kind != "" {
				kind = ops[sub].Kind
			}
		}
		sv := &StepView{
			Index: s.step, SubOp: s.subOp, Title: st.Title, Description: st.Description,
			Kind: kind, Unfold: st.Unfold, OpCount: opCount,
		}
		if target != nil {
			sv.HasLine = true
			sv.LineA = target.CreaseA
			sv.LineB = target.CreaseB
			sv.Kind = target.Kind
			if sv.Kind == "" {
				sv.Kind = kind
			}
		} else if a, b, err := fold.Line(st.FoldBoundary, sh); err == nil && sh.Width > 0 && sh.Height > 0 {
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
	for _, lv := range s.legacyViews {
		v.History = append(v.History, lv)
	}
	for _, qv := range s.quarantineViews {
		v.History = append(v.History, qv)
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
	if err := check("trim", a.Trim != nil); err != nil {
		return err
	}
	if err := check("dragStart", a.DragStart != nil); err != nil {
		return err
	}
	if err := check("dragEnd", a.DragEnd != nil); err != nil {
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

// SetPersist installs the persistence callbacks invoked inside the Act
// transaction. save is called whenever an action reports Dirty; recoverFn is
// called by the `reload_store` action to re-read the main save and verify its
// digest against an unconfirmed publish.
//
// Transaction rules (stage 4 P0):
//   - Status failed / read_only / frozen (nothing written): roll back the
//     whole session snapshot and report the error truthfully.
//   - Status saved (published and read-back confirmed, possibly with a
//     durability Warning): adopt the applied state and keep the warning.
//   - Status unconfirmed (published but not confirmed): adopt the applied
//     state (never show stale memory over a possibly new disk), freeze writes
//     with PersistFrozen and require reload+digest verification before any
//     further write. No automatic retry is attempted.
func (s *Session) SetPersist(save PersistFunc, recoverFn RecoverFunc) {
	s.persist = save
	s.recoverFn = recoverFn
}

// SetStoreRecovery installs the explicit user-choice recovery callbacks
// (accept a validated current main / restore a verified backup). They are only
// invoked by the accept_store / restore_backup_store actions while frozen.
func (s *Session) SetStoreRecovery(acceptFn, restoreFn RecoverFunc) {
	s.acceptFn = acceptFn
	s.restoreFn = restoreFn
}

// StartPersistFrozen marks a freshly created session as write-frozen because a
// durable pending-publish marker survived a previous process. expectedDigest
// may be empty for a corrupt marker; in that case only an explicit
// accept/restore choice can lift the freeze.
func (s *Session) StartPersistFrozen(expectedDigest, message string) {
	s.persistFrozen = true
	s.persistExpected = expectedDigest
	if message == "" {
		message = "检测到上次保存未确认完成，写入已冻结；请选择接受经校验的当前主档或恢复已验证备份"
	}
	s.persistInfo = PersistOutcome{
		Status: "frozen", NeedsRecovery: true, Frozen: true,
		EntriesDigest: expectedDigest, Error: message,
	}
}

func normalizePersistOutcome(res PersistOutcome) PersistOutcome {
	originalStatus := res.Status
	if res.Status == "" {
		switch {
		case res.OK && res.Confirmed && !res.Frozen && !res.NeedsRecovery && res.Error == "":
			res.Status = "saved"
		case res.Published:
			res.Status = "unconfirmed"
		case res.Frozen || res.NeedsRecovery:
			res.Status = "frozen"
		default:
			res.Status = "failed"
		}
	}
	switch res.Status {
	case "saved":
		// Never let status=saved whitewash conflicting failure/freeze fields.
		if !res.OK || !res.Confirmed || res.Frozen || res.NeedsRecovery || res.Error != "" {
			if res.Published || res.MainChanged {
				res.Status = "unconfirmed"
				res.OK = false
				res.Published = true
				res.MainChanged = true
				res.Confirmed = false
				res.NeedsRecovery = true
				res.Frozen = true
				if res.Error == "" {
					res.Error = "保存结果状态矛盾：saved 与确认/冻结字段不一致，按发布后未确认冻结处理"
				}
			} else {
				res.Status = "failed"
				res.OK = false
				res.Published = false
				res.MainChanged = false
				res.Confirmed = false
				if res.Frozen || res.NeedsRecovery {
					res.Frozen = true
					res.NeedsRecovery = true
					if res.Error == "" {
						res.Error = "保存结果状态矛盾：saved 却带冻结/恢复标记，保守保持写入冻结"
					}
				} else {
					res.Frozen = false
					res.NeedsRecovery = false
					if res.Error == "" {
						res.Error = "保存结果状态矛盾：saved 但 OK/Confirmed 不成立，按失败回滚处理"
					}
				}
			}
		}
	case "unconfirmed":
		res.OK = false
		res.Published = true
		res.MainChanged = true
		res.Confirmed = false
		res.NeedsRecovery = true
		res.Frozen = true
		if res.Error == "" {
			res.Error = "主存档已发布但回读未确认"
		}
	case "failed", "read_only":
		res.OK = false
		res.Confirmed = false
		if res.Published || res.MainChanged {
			res.Status = "unconfirmed"
			res.Published = true
			res.MainChanged = true
			res.NeedsRecovery = true
			res.Frozen = true
			if res.Error == "" {
				res.Error = "保存结果状态矛盾：失败状态却标记已发布，按未确认冻结处理"
			}
		} else {
			res.Published = false
			res.MainChanged = false
			// A contradictory failure that also asks for freeze/recovery must
			// stay frozen: never clear existing Frozen/NeedsRecovery flags.
			if res.Frozen || res.NeedsRecovery {
				res.NeedsRecovery = true
				res.Frozen = true
				if res.Error == "" {
					res.Error = "保存结果状态矛盾：失败状态却带冻结/恢复标记，保守保持写入冻结"
				}
			}
		}
	case "frozen":
		res.OK = false
		res.Confirmed = false
		res.NeedsRecovery = true
		res.Frozen = true
		if res.Published || res.MainChanged {
			res.Status = "unconfirmed"
			res.Published = true
			res.MainChanged = true
			if res.Error == "" {
				res.Error = "存档写入已冻结且包含发布痕迹，按未确认冻结处理并保留发布证据"
			}
		} else if res.Error == "" {
			res.Error = "存档写入处于冻结状态，需要重新核对或恢复"
		}
	case "recovered":
		if !res.OK || !res.Recovered || res.NeedsRecovery || res.Frozen || res.Error != "" {
			res.Status = "unconfirmed"
			res.OK = false
			res.Confirmed = false
			res.Recovered = false
			res.NeedsRecovery = true
			res.Frozen = true
			res.Published = false
			res.MainChanged = false
			if res.Error == "" {
				res.Error = "恢复核对结果状态矛盾，继续保持写入冻结"
			}
		}
	case "no_recovery":
		// A clean "nothing to recover" answer is only valid when it carries no
		// recovery/freeze/error flags at all; anything else is contradictory and
		// must stay conservatively frozen.
		if !res.OK || res.Recovered || res.NeedsRecovery || res.Frozen || res.Error != "" || res.Confirmed || res.Published || res.MainChanged {
			res.Status = "frozen"
			res.OK = false
			res.Confirmed = false
			res.Recovered = false
			res.NeedsRecovery = true
			res.Frozen = true
			res.Published = false
			res.MainChanged = false
			if res.Error == "" {
				res.Error = "恢复结果状态矛盾：no_recovery 带冻结/恢复/确认标记，保守保持写入冻结"
			}
		}
	default:
		res.OK = false
		res.Confirmed = false
		res.Recovered = false
		if res.Published || res.MainChanged {
			res.Status = "unconfirmed"
			res.NeedsRecovery = true
			res.Frozen = true
			if res.Error == "" {
				res.Error = fmt.Sprintf("未知持久化状态 %q 且标记已发布，按未确认冻结处理", originalStatus)
			}
		} else if res.Frozen || res.NeedsRecovery {
			res.Status = "frozen"
			res.NeedsRecovery = true
			res.Frozen = true
			if res.Error == "" {
				res.Error = fmt.Sprintf("未知持久化状态 %q 且带冻结标记，保守保持写入冻结", originalStatus)
			}
		} else {
			res.Status = "failed"
			res.Published = false
			res.MainChanged = false
			if res.Error == "" {
				res.Error = fmt.Sprintf("未知持久化状态 %q，按失败处理", originalStatus)
			}
		}
	}
	return res
}

// storageEntriesDigest is the canonical digest of a storage entries map
// (encoding/json sorts map keys). Empty or marshal-failed digests never match.
func storageEntriesDigest(entries map[string]string) string {
	if entries == nil {
		return ""
	}
	raw, err := json.Marshal(entries)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// Act applies one action as an atomic transaction.
func (s *Session) Act(a Action) (Outcome, error) {
	if a.Type == "reload_store" {
		if err := a.only(); err != nil {
			return Outcome{State: s.view()}, err
		}
		return s.reloadStore()
	}
	if a.Type == "accept_store" || a.Type == "restore_backup_store" {
		if err := a.only(); err != nil {
			return Outcome{State: s.view()}, err
		}
		return s.recoverByChoice(a.Type)
	}
	snap := s.clone()
	out, err := s.actInner(a)
	if err != nil {
		s.restore(snap)
		return Outcome{State: s.view()}, err
	}
	if out.Dirty && s.persist != nil {
		if s.persistFrozen {
			s.restore(snap)
			res := normalizePersistOutcome(PersistOutcome{
				Status:        "frozen",
				NeedsRecovery: true,
				Frozen:        true,
				EntriesDigest: s.expectedPersistDigest(),
				Error:         "存档处于写入冻结：上次发布尚未确认，请先重新加载并核对主存档摘要",
			})
			return Outcome{State: s.view(), Persist: res, PersistFrozen: true},
				fmt.Errorf("存档写入已冻结，本次操作未写入并已回滚：上次发布结果尚未确认，请重新加载并核对主存档摘要后再试")
		}
		res := normalizePersistOutcome(s.persist(s.StorageSnapshot()))
		switch res.Status {
		case "unconfirmed":
			// Published but unconfirmed: adopt the applied state, freeze
			// writes, surface the structured outcome. Never roll back onto
			// stale memory and never auto-retry the save.
			s.persistFrozen = true
			s.persistInfo = res
			s.persistExpected = res.EntriesDigest
			out.Persist = res
			out.PersistFrozen = true
			out.State = s.view()
			return out, nil
		case "saved":
			s.persistFrozen = false
			s.persistInfo = res
			s.persistExpected = ""
			out.Persist = res
			out.PersistFrozen = false
			out.State = s.view()
			return out, nil
		default:
			// Nothing was published (pre-publish failure, read-only lock loss
			// or frozen refusal): roll back the entire transaction.
			msg := res.Error
			if msg == "" {
				msg = "存档保存失败"
			}
			if res.Status == "read_only" && !strings.HasPrefix(msg, "只读") {
				msg = "只读模式：" + msg
			}
			s.restore(snap)
			out := Outcome{State: s.view(), Persist: res, PersistFrozen: s.persistFrozen}
			if res.Frozen || res.NeedsRecovery {
				// The transaction state rolled back, but the store reported a
				// frozen/pending condition (e.g. durable marker dir-sync failed
				// and cleanup could not be confirmed). Keep the session frozen
				// so UI state and subsequent writes agree with the store.
				s.persistFrozen = true
				s.persistExpected = res.EntriesDigest
				s.persistInfo = res
				out.State = s.view()
				out.PersistFrozen = true
			}
			return out,
				fmt.Errorf("存档保存失败，操作已回滚: %s", msg)
		}
	}
	// Non-dirty actions carry no new persistence outcome, except that a
	// frozen session must keep advertising its frozen state and warning.
	if s.persistFrozen {
		out.Persist = s.persistInfo
		out.PersistFrozen = true
	}
	return out, nil
}

func (s *Session) expectedPersistDigest() string {
	// Only trust the independently recorded digest captured at freeze time;
	// never allow a failed reload's persistInfo.EntriesDigest to supply it.
	return s.persistExpected
}

// activeFlightID returns the flight whose authoritative samples may be shown
// on the current screen (flight or result), or "" otherwise.
func (s *Session) activeFlightID() string {
	if (s.screen == ScreenFlight || s.screen == ScreenResult) && s.lastFlight != nil {
		return s.lastFlight.ID
	}
	return ""
}

// recoverByChoice applies an explicit user decision after an unconfirmed
// publish: accept the validated current main or restore the verified backup.
// On success the session replaces its in-memory storage with the verified
// entries returned by the store and reloads history/draft from them.
func (s *Session) recoverByChoice(kind string) (Outcome, error) {
	s.clearNotice()
	if !s.persistFrozen {
		s.setNotice("当前存档无需恢复", "info")
		return Outcome{State: s.view(), ActiveFlightID: s.activeFlightID()}, nil
	}
	fn := s.acceptFn
	label := "接受当前主档"
	if kind == "restore_backup_store" {
		fn = s.restoreFn
		label = "恢复已验证备份"
	}
	if fn == nil {
		s.setNotice("当前存储不支持"+label, "warn")
		return Outcome{State: s.view(), ActiveFlightID: s.activeFlightID()}, fmt.Errorf("当前存储不支持%s", label)
	}
	res := normalizePersistOutcome(fn())
	if res.Status == "recovered" && res.OK && res.Recovered && !res.NeedsRecovery && !res.Frozen && res.Error == "" &&
		res.RecoveredEntries != nil && res.EntriesDigest != "" && storageEntriesDigest(res.RecoveredEntries) == res.EntriesDigest && res.MainSHA256 != "" {
		s.store = game.NewMemStorageFrom(res.RecoveredEntries)
		s.history = nil
		s.legacyRaw = nil
		s.legacyViews = nil
		s.quarantined = nil
		s.quarantineViews = nil
		s.archived = nil
		s.historyCorrupt = false
		s.loadHistory()
		s.loadDraftQuiet()
		s.lastFlight = nil
		s.cancelToken()
		s.leaveDaily()
		s.screen = ScreenHome
		s.persistFrozen = false
		s.persistExpected = ""
		s.persistInfo = res
		notice := res.Notice
		if notice == "" {
			notice = "已" + label + "并重新加载，写入冻结已解除"
		}
		s.setNotice(notice, "good")
		return Outcome{State: s.view(), ActiveFlightID: "", Persist: res, PersistFrozen: false}, nil
	}
	if res.Error == "" {
		res.Error = label + "失败，继续保持写入冻结"
	}
	res.Status = "unconfirmed"
	res.OK = false
	res.Confirmed = false
	res.Recovered = false
	res.NeedsRecovery = true
	res.Frozen = true
	res.Published = false
	res.MainChanged = false
	s.persistInfo = res
	return Outcome{State: s.view(), ActiveFlightID: s.activeFlightID(), Persist: res, PersistFrozen: true}, fmt.Errorf("%s", res.Error)
}

// reloadStore re-reads the main save and compares its digest with the
// unconfirmed publish. Only a verified match clears the write freeze.
func (s *Session) reloadStore() (Outcome, error) {
	s.clearNotice()
	if !s.persistFrozen {
		s.setNotice("当前存档无需重新加载核对", "info")
		return Outcome{State: s.view(), ActiveFlightID: s.activeFlightID()}, nil
	}
	if s.recoverFn == nil {
		return Outcome{State: s.view(), ActiveFlightID: s.activeFlightID()}, fmt.Errorf("当前存储不支持重新加载核对")
	}
	expected := s.expectedPersistDigest()
	res := normalizePersistOutcome(s.recoverFn())
	verified := false
	mismatchReason := ""
	switch {
	case expected == "":
		mismatchReason = "冻结时未记录期望摘要，无法安全解除写入冻结"
	case res.Status != "recovered" || !res.OK || !res.Recovered || res.NeedsRecovery || res.Frozen || res.Error != "":
		mismatchReason = res.Error
	case res.EntriesDigest == "" || res.EntriesDigest != expected:
		mismatchReason = fmt.Sprintf("恢复结果摘要与冻结时不一致（期望 %s，实际 %s），继续保持写入冻结", expected, res.EntriesDigest)
	case res.RecoveredEntries == nil:
		mismatchReason = "恢复结果未返回校验内容，无法安全解除写入冻结"
	case storageEntriesDigest(res.RecoveredEntries) != expected:
		mismatchReason = "恢复结果内容摘要与冻结时不一致，继续保持写入冻结"
	case storageEntriesDigest(s.StorageSnapshot()) != expected:
		mismatchReason = "会话内存快照与冻结时摘要不一致，继续保持写入冻结"
	default:
		verified = true
	}
	if verified {
		res.Status = "recovered"
		res.Frozen = false
		res.NeedsRecovery = false
		res.Error = ""
		s.persistFrozen = false
		s.persistInfo = res
		s.persistExpected = ""
		notice := res.Notice
		if notice == "" {
			notice = "已重新加载主存档并核对摘要一致，写入已恢复"
		}
		s.setNotice(notice, "good")
		return Outcome{State: s.view(), ActiveFlightID: s.activeFlightID(), Persist: res, PersistFrozen: false}, nil
	}
	// Recovery failed or digest mismatched: keep the write freeze and report
	// the structured state; never trust a bare boolean.
	if mismatchReason == "" {
		mismatchReason = "重新加载核对失败，继续保持写入冻结"
	}
	res.Status = "unconfirmed"
	res.OK = false
	res.Confirmed = false
	res.Recovered = false
	res.NeedsRecovery = true
	res.Frozen = true
	res.Published = false
	res.MainChanged = false
	res.Error = mismatchReason
	// Keep the frozen expected digest across failed reload attempts in its own
	// field, while leaving res.EntriesDigest as the actual observed digest.
	s.persistInfo = res
	return Outcome{State: s.view(), ActiveFlightID: s.activeFlightID(), Persist: res, PersistFrozen: true}, fmt.Errorf("%s", res.Error)
}

func (s *Session) actInner(a Action) (Outcome, error) {
	s.clearNotice()
	out := Outcome{}
	var err error
	dirty := false
	dragAccepted := false
	dragRejected := false
	dragStatus := ""
	dragProgress := 0.0
	dragMessage := ""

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
		s.subOp = 0
		s.adjustments = nil
		s.trim = paper.TrimConfig{}
		s.draftHist = draft.CreateHistory()
		s.screen = ScreenPaper
		s.lastFlight = nil
		s.leaveDaily()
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
		if s.screen != ScreenPaper {
			err = fmt.Errorf("当前不在选纸界面，禁止重置折叠草稿")
			break
		}
		if _, ok := s.planeInfo(s.planeID); !ok || s.totalSteps == 0 {
			err = fmt.Errorf("未选择有效机型")
			break
		}
		s.screen = ScreenFold
		s.step = 0
		s.subOp = 0
		s.adjustments = nil
		s.trim = paper.TrimConfig{}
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
		curStep, curSub := d.History.Cursor.Step, d.History.Cursor.SubOp
		if curStep < 0 || curStep > s.totalSteps || curSub < 0 {
			err = fmt.Errorf("草稿步数越界")
			break
		}
		if curStep == s.totalSteps {
			if curSub != 0 {
				err = fmt.Errorf("草稿游标越界")
				break
			}
		} else if curSub >= s.opCountAt(curStep) {
			err = fmt.Errorf("草稿子操作越界")
			break
		}
		s.step, s.subOp = curStep, curSub
		s.adjustments = draft.SnapshotAdjustments(d.History.Cursor)
		s.draftHist.Cursor = s.snapshotForCursor(s.cursorNow())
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
		if s.isFoldComplete() {
			err = fmt.Errorf("已完成全部折序")
			break
		}
		ns, no := draft.NextCursor(s.step, s.subOp, s.steps)
		next := fold.Cursor{Step: ns, SubOp: no}
		if fold.CursorsEqual(next, s.cursorNow()) {
			err = fmt.Errorf("已完成全部折序")
			break
		}
		s.moveCursorTo(next, nil)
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
		if s.step == 0 && s.subOp == 0 {
			err = fmt.Errorf("已在第一步")
			break
		}
		s.applyUndoHistory(s.undoOnce())
		if err = s.saveDraft(); err == nil {
			dirty = true
		}
	case "fold_undo":
		if err = a.only(); err != nil {
			break
		}
		if s.screen != ScreenFold {
			err = fmt.Errorf("当前不在折纸界面")
			break
		}
		h := draft.UndoHistory(s.draftHist)
		if draftCursorsEqual(fold.Cursor{Step: h.Cursor.Step, SubOp: h.Cursor.SubOp}, s.cursorNow()) {
			err = fmt.Errorf("没有可撤销的折纸步骤")
			break
		}
		s.applyUndoHistory(h)
		if err = s.saveDraft(); err == nil {
			dirty = true
			s.setNotice("已撤销到上一步（草稿已保存）", "info")
		}
	case "fold_redo":
		if err = a.only(); err != nil {
			break
		}
		if s.screen != ScreenFold {
			err = fmt.Errorf("当前不在折纸界面")
			break
		}
		h := draft.RedoHistory(s.draftHist)
		if draftCursorsEqual(fold.Cursor{Step: h.Cursor.Step, SubOp: h.Cursor.SubOp}, s.cursorNow()) {
			err = fmt.Errorf("没有可重做的折纸步骤")
			break
		}
		s.applyUndoHistory(h)
		if err = s.saveDraft(); err == nil {
			dirty = true
			s.setNotice("已重做到下一步（草稿已保存）", "info")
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
		target := fold.Cursor{Step: *a.Step, SubOp: 0}
		if !fold.CursorsEqual(target, s.cursorNow()) {
			s.moveCursorTo(target, nil)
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
		s.step, s.subOp = 0, 0
		s.adjustments = nil
		s.draftHist = draft.CreateHistory()
		if err = s.saveDraft(); err == nil {
			dirty = true
		}
		s.setNotice("已重置折序并更新草稿", "info")
	case "fold_drag":
		if err = a.only("dragStart", "dragEnd"); err != nil {
			break
		}
		if s.screen != ScreenFold {
			err = fmt.Errorf("当前不在折纸界面")
			break
		}
		if a.DragStart == nil || a.DragEnd == nil {
			err = fmt.Errorf("缺少拖拽起止坐标")
			break
		}
		if s.isFoldComplete() {
			err = fmt.Errorf("已完成全部折序，没有可拖动的折痕")
			break
		}
		for i, pt := range []*[2]float64{a.DragStart, a.DragEnd} {
			if !game.Finite((*pt)[0]) || !game.Finite((*pt)[1]) {
				err = fmt.Errorf("拖拽坐标必须是有限数")
				break
			}
			if (*pt)[0] < -0.01 || (*pt)[0] > 1.01 || (*pt)[1] < -0.01 || (*pt)[1] > 1.01 {
				err = fmt.Errorf("拖拽位置在纸张之外（第 %d 个坐标）", i+1)
				break
			}
		}
		if err != nil {
			break
		}
		target, terr := s.resolveTarget()
		if terr != nil {
			err = terr
			break
		}
		if target == nil {
			err = fmt.Errorf("当前没有可拖动的折痕目标")
			break
		}
		sh := s.sheet()
		startPt := fold.Point{X: a.DragStart[0] * sh.Width, Y: a.DragStart[1] * sh.Height}
		endPt := fold.Point{X: a.DragEnd[0] * sh.Width, Y: a.DragEnd[1] * sh.Height}
		if !fold.IsGrabHit(target, startPt) {
			dragRejected = true
			dragStatus = string(fold.DragIdle)
			dragMessage = "未抓到可拖动的纸角/纸边，未改变任何折痕"
			s.setNotice(dragMessage, "info")
			break
		}
		ev := fold.EvaluateDrag(target, startPt, endPt)
		dragStatus = string(ev.Status)
		dragProgress = ev.Progress
		if !ev.ShouldCommit {
			dragRejected = true
			dragMessage = fmt.Sprintf("未到折叠位置（进度 %.0f%%），保持当前步骤", ev.Progress*100)
			s.setNotice(dragMessage, "info")
			break
		}
		ns, no := draft.NextCursor(s.step, s.subOp, s.steps)
		next := fold.Cursor{Step: ns, SubOp: no}
		var edit *draft.Edit
		quality := 1.0
		if !target.IsFlip && !target.IsUnfold {
			quality = fold.FoldAccuracy(target, startPt, endPt)
			edit = &draft.Edit{Score: quality}
			dx := endPt.X - target.TargetPoint.X
			dy := endPt.Y - target.TargetPoint.Y
			if _, offset, ok := fold.OffsetFromMiss(sh, target.Step, target.SubOp,
				fold.CreaseOffset{AX: dx, AY: dy, BX: dx, BY: dy}); ok {
				key := fold.AdjustmentKey(target.Step, target.SubOp)
				cand := cloneFoldAdjustments(s.adjustments)
				if cand == nil {
					cand = fold.Adjustments{}
				}
				cand[key] = offset
				adjProg := fold.AdjustProgram(s.steps, cand)
				if _, rerr := fold.Replay(sh, len(adjProg), adjProg); rerr == nil {
					// Commit the miss as real geometry, mirroring web commitWorkshopFold.
					s.adjustments = cand
					edit.Offset = &draft.Offset{AX: offset.AX, AY: offset.AY, BX: offset.BX, BY: offset.BY}
				}
			}
		}
		s.moveCursorTo(next, edit)
		if err = s.saveDraft(); err == nil {
			dirty = true
		}
		dragAccepted = true
		if target.IsFlip {
			s.setNotice("翻面完成（草稿已保存）", "info")
		} else if target.IsUnfold {
			s.setNotice("展开完成（草稿已保存）", "info")
		} else if edit != nil && edit.Offset != nil {
			s.setNotice(fmt.Sprintf("折叠已记录：折痕精度 %.0f%%，偏差已写入真实几何", quality*100), "info")
		} else {
			s.setNotice(fmt.Sprintf("折叠已记录：折痕精度 %.0f%%", quality*100), "info")
		}
	case "to_launch":
		if err = a.only(); err != nil {
			break
		}
		if s.screen != ScreenFold || !s.isFoldComplete() {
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
		if s.daily != nil {
			frozen := s.daily.Challenge.Wind
			if a.Wind != nil && *a.Wind != frozen.Head {
				err = fmt.Errorf("%s", dailyWindFrozenMessage(frozen.Head, frozen.Cross))
				break
			}
			if a.Crosswind != nil && *a.Crosswind != frozen.Cross {
				err = fmt.Errorf("%s", dailyWindFrozenMessage(frozen.Head, frozen.Cross))
				break
			}
			t.Wind, t.Crosswind = frozen.Head, frozen.Cross
		}
		if err = ValidateThrow(t); err != nil {
			break
		}
		s.angle, s.speed, s.wind, s.crosswind = t.Angle, t.Speed, t.Wind, t.Crosswind
	case "set_trim":
		if err = a.only("trim"); err != nil {
			break
		}
		if s.screen != ScreenLaunch {
			err = fmt.Errorf("只能在发射台调整机翼调校")
			break
		}
		if a.Trim == nil {
			err = fmt.Errorf("缺少调校参数")
			break
		}
		validated, verr := paper.ValidateTrim(*a.Trim)
		if verr != nil {
			err = verr
			break
		}
		s.trim = validated
	case "throw":
		if err = a.only(); err != nil {
			break
		}
		if s.screen != ScreenLaunch {
			err = fmt.Errorf("只能在发射台投掷")
			break
		}
		if !s.isFoldComplete() || s.totalSteps == 0 {
			err = fmt.Errorf("请先完成全部折序")
			break
		}
		if s.daily != nil {
			// Freeze wind before simulation so the simulated flight and its
			// recorded metadata cannot diverge (M7).
			frozen := s.daily.Challenge.Wind
			s.wind, s.crosswind = frozen.Head, frozen.Cross
		}
		if err = ValidateThrow(ThrowView{Angle: s.angle, Speed: s.speed, Wind: s.wind, Crosswind: s.crosswind}); err != nil {
			break
		}
		var rec *flightRecord
		rec, err = s.runFlight()
		if err != nil {
			break
		}
		if s.daily != nil {
			s.daily.FlightID = rec.ID
			s.daily.Result = nil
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
			if fn, bound := s.lastFlight, s.snapshot.Matches(s.appState.Tokens.SessionID(), s.appState.Tokens.CurrentThrow()); !bound || fn.PlaneID != s.snapshot.PlaneID {
				err = fmt.Errorf("投掷快照已失效，不能结算")
				break
			}
			s.lastFlight.Settled = true
			if s.daily != nil && s.lastFlight.ID == s.daily.FlightID {
				var dailyDirty bool
				dailyDirty, err = s.settleDailyFlight(s.daily, s.lastFlight)
				if err != nil {
					break
				}
				dirty = dailyDirty
			} else {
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
		s.subOp = 0
		s.adjustments = nil
		s.trim = paper.TrimConfig{}
		s.draftHist = draft.CreateHistory()
		s.screen = ScreenPaper
	case "back_home":
		if err = a.only(); err != nil {
			break
		}
		if s.lastFlight != nil && !s.lastFlight.Settled {
			s.cancelToken()
		}
		s.lastFlight = nil
		s.leaveDaily()
		s.screen = ScreenHome
	case "open_history":
		if err = a.only(); err != nil {
			break
		}
		if s.lastFlight != nil && !s.lastFlight.Settled {
			s.cancelToken()
		}
		s.lastFlight = nil
		s.leaveDaily()
		s.screen = ScreenHistory
	case "open_daily":
		if err = a.only(); err != nil {
			break
		}
		s.openDaily()
	case "start_daily":
		if err = a.only("planeId"); err != nil {
			break
		}
		if err = s.startDaily(a.PlaneID); err != nil {
			break
		}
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
				rec := s.history[i]
				found = &rec
				break
			}
		}
		if found == nil {
			for _, lv := range s.legacyViews {
				if lv.ID == a.ID {
					err = fmt.Errorf("该记录为旧版只读格式，缺少冻结折痕/调校输入，无法可信重建几何，已拒绝回放")
					break
				}
			}
			if err != nil {
				break
			}
			for _, qv := range s.quarantineViews {
				if qv.ID == a.ID {
					err = fmt.Errorf("该记录已隔离只读保留（%s），无法回放", qv.Reason)
					break
				}
			}
			if err != nil {
				break
			}
			err = fmt.Errorf("历史记录不存在: %q", a.ID)
			break
		}
		fresh, rerr := replayFrozenRecord(*found)
		if rerr != nil {
			err = fmt.Errorf("历史记录无法可信回放: %w", rerr)
			break
		}
		// A history replay is a fresh settled flight: cancel any unsettled
		// throw token, leave daily mode and reset stale fold undo history.
		s.cancelToken()
		s.leaveDaily()
		s.draftHist = draft.CreateHistory()
		s.planeID, s.paperID, s.gsm, s.grade = found.PlaneID, found.PaperID, found.GSM, found.Grade
		s.angle, s.speed, s.wind, s.crosswind = found.Angle, found.Speed, found.Wind, found.Crosswind
		s.adjustments = foldAdjustmentsFromJSON(found.Adjustments)
		s.trim = found.Trim
		s.loadSteps()
		s.step = s.totalSteps
		s.subOp = 0
		s.lastFlight = fresh
		s.screen = ScreenFlight
		s.setNotice("正在重播历史记录（已校验几何、请求与样本摘要）", "info")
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
			s.subOp = 0
			s.adjustments = nil
		}
		dirty = true
		s.setNotice("已清除草稿", "info")
	case "clear_history":
		if err = a.only(); err != nil {
			break
		}
		if len(s.history) == 0 && len(s.legacyRaw) == 0 && len(s.quarantined) == 0 {
			break
		}
		hadRaw := len(s.legacyRaw) > 0 || len(s.quarantined) > 0
		s.history = nil
		if hadRaw {
			// Deletes only current valid records; legacy/quarantined evidence is
			// rewritten into the v2 envelope untouched.
			if err = s.saveHistory(); err != nil {
				break
			}
			s.setNotice("已清空当前版本飞行记录；旧版/隔离记录只读保留", "info")
		} else {
			res := game.DeleteCurrent(s.store, historyCurrentKey(), historyCandidateKeys())
			if res.Err != nil {
				err = res.Err
				break
			}
			s.historyCorrupt = false
			s.setNotice("已清空当前版本飞行历史", "info")
		}
		dirty = true
	default:
		err = fmt.Errorf("未知动作: %q", a.Type)
	}
	if err != nil {
		// The Act wrapper restores the complete pre-action snapshot.
		return Outcome{State: s.view()}, err
	}
	s.loadDraftQuiet()
	out.State = s.view()
	out.Dirty = dirty
	out.DragAccepted = dragAccepted
	out.DragRejected = dragRejected
	out.DragStatus = dragStatus
	out.DragProgress = dragProgress
	out.DragMessage = dragMessage
	// Emit samples once when a new flight becomes active (throw or history
	// replay); settle/replay_last keep the same flight token.
	if (a.Type == "throw" || a.Type == "replay_history") && s.lastFlight != nil {
		out.Flight = &FlightOutcome{
			ID: s.lastFlight.ID, View: *s.flightView(s.lastFlight),
			Samples:       append([]model.Sample(nil), s.lastFlight.Samples...),
			RequestDigest: s.lastFlight.RequestDigest, GeometryDigest: s.lastFlight.GeometryDigest,
			MeshReq: s.meshRequestForRecord(s.lastFlight),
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
		out.State.Notice = "发现旧版或损坏的历史记录，已隔离只读保留原始数据，不混入当前历史且不可回放"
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
		s.draftView = draft.WorkshopDraft{}
		return
	}
	s.draftExists = true
	s.draftView = d
}

// advanceFold moves the fold cursor, dropping adjustments at or beyond the
// destination and keeping the draft history consistent.
func (s *Session) advanceFold(target int) {
	// Moving the cursor to (target, 0) drops any adjustment on target or later
	// steps (including a partial sub-operation at the current step).
	for k := range s.adjustments {
		var step, sub int
		if _, err := fmt.Sscanf(k, "%d:%d", &step, &sub); err != nil || step >= target {
			delete(s.adjustments, k)
		}
	}
	s.step = target
	s.subOp = 0
	next := draft.Snapshot{Step: target, SubOp: 0, Edits: map[string]draft.Edit{}}
	for k, o := range s.adjustments {
		// Preserve recorded fold quality/edit metadata (including zero scores).
		e, ok := s.draftHist.Cursor.Edits[k]
		if !ok || e.Score < 0 {
			e = draft.Edit{Score: 1}
		}
		e.Offset = &draft.Offset{AX: o.AX, AY: o.AY, BX: o.BX, BY: o.BY}
		next.Edits[k] = e
	}
	// Preserve offset-free scores on steps strictly before target.
	for k, e := range s.draftHist.Cursor.Edits {
		var step, sub int
		if _, err := fmt.Sscanf(k, "%d:%d", &step, &sub); err == nil && step < target {
			if _, exists := next.Edits[k]; !exists {
				next.Edits[k] = e
			}
		}
	}
	hist := draft.PushHistory(s.draftHist, draft.SnapshotAt(s.draftHist.Cursor, next, nil))
	if hist.Cursor.Step == target && hist.Cursor.SubOp == 0 {
		// PushHistory is a no-op when the cursor coordinates are unchanged;
		// still update the pruned edits and reset any stale sub-operation.
		hist.Cursor = next
	}
	if hist.Cursor.Edits == nil {
		hist.Cursor.Edits = map[string]draft.Edit{}
	}
	s.draftHist = hist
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

// --- transaction snapshot helpers -----------------------------------------

func cloneHistoryRecords(in []historyRecord) []historyRecord {
	if len(in) == 0 {
		return nil
	}
	out := make([]historyRecord, len(in))
	for i, r := range in {
		cp := r
		cp.Adjustments = cloneAdjustmentsJSON(r.Adjustments)
		cp.Samples = append([]model.Sample(nil), r.Samples...)
		out[i] = cp
	}
	return out
}

func cloneDraftSnapshot(sn draft.Snapshot) draft.Snapshot {
	cp := sn
	if sn.Edits != nil {
		edits := make(map[string]draft.Edit, len(sn.Edits))
		for k, e := range sn.Edits {
			if e.Offset != nil {
				o := *e.Offset
				e.Offset = &o
			}
			edits[k] = e
		}
		cp.Edits = edits
	} else {
		cp.Edits = map[string]draft.Edit{}
	}
	return cp
}

func cloneDraftHistory(h draft.History) draft.History {
	out := draft.History{Cursor: cloneDraftSnapshot(h.Cursor)}
	if h.UndoStack != nil {
		out.UndoStack = make([]draft.Snapshot, len(h.UndoStack))
		for i, sn := range h.UndoStack {
			out.UndoStack[i] = cloneDraftSnapshot(sn)
		}
	}
	if h.RedoStack != nil {
		out.RedoStack = make([]draft.Snapshot, len(h.RedoStack))
		for i, sn := range h.RedoStack {
			out.RedoStack[i] = cloneDraftSnapshot(sn)
		}
	}
	return out
}

func cloneDraftView(d draft.WorkshopDraft) draft.WorkshopDraft {
	cp := d
	cp.History = cloneDraftHistory(d.History)
	return cp
}

func cloneFoldAdjustments(in fold.Adjustments) fold.Adjustments {
	if len(in) == 0 {
		return nil
	}
	out := make(fold.Adjustments, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func (s *Session) clone() *Session {
	cp := *s
	cp.store = game.NewMemStorageFrom(s.StorageSnapshot())
	cp.steps = append([]fold.FoldStep(nil), s.steps...)
	cp.adjustments = cloneFoldAdjustments(s.adjustments)
	cp.draftHist = cloneDraftHistory(s.draftHist)
	cp.history = cloneHistoryRecords(s.history)
	if len(s.legacyRaw) > 0 {
		cp.legacyRaw = make([]json.RawMessage, len(s.legacyRaw))
		for i, raw := range s.legacyRaw {
			cp.legacyRaw[i] = append(json.RawMessage(nil), raw...)
		}
	}
	cp.legacyViews = append([]HistorySummary(nil), s.legacyViews...)
	if len(s.quarantined) > 0 {
		cp.quarantined = make([]quarantinedRecord, len(s.quarantined))
		for i, q := range s.quarantined {
			q.Raw = append(json.RawMessage(nil), q.Raw...)
			cp.quarantined[i] = q
		}
	}
	cp.quarantineViews = append([]HistorySummary(nil), s.quarantineViews...)
	cp.archived = append([]string(nil), s.archived...)
	if s.lastFlight != nil {
		lf := *s.lastFlight
		lf.Samples = append([]model.Sample(nil), s.lastFlight.Samples...)
		lf.Adjustments = cloneAdjustmentsJSON(s.lastFlight.Adjustments)
		cp.lastFlight = &lf
	}
	if s.daily != nil {
		dr := *s.daily
		if s.daily.Result != nil {
			rr := *s.daily.Result
			dr.Result = &rr
		}
		cp.daily = &dr
	}
	cp.tokens = s.tokens.Clone()
	cp.appState = s.appState
	cp.appState.Tokens = cp.tokens
	cp.draftView = cloneDraftView(s.draftView)
	return &cp
}

func (s *Session) restore(snap *Session) {
	persist := s.persist
	recoverFn := s.recoverFn
	acceptFn := s.acceptFn
	restoreFn := s.restoreFn
	*s = *snap
	s.persist = persist
	s.recoverFn = recoverFn
	s.acceptFn = acceptFn
	s.restoreFn = restoreFn
}

// View returns the current presentation snapshot (used by adapters and tests).
func (s *Session) View() StateView { return s.view() }
