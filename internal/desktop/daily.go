package desktop

import (
	"fmt"
	"math"
	"time"

	"foldfly/internal/game"
	"foldfly/internal/game/challenge"
	"foldfly/internal/game/daily"
	"foldfly/internal/game/draft"
	"foldfly/internal/paper"
)

// dailyRun is the frozen daily challenge of an in-progress run. The date,
// seed, rules version, event, wind, target line and scoring unit are frozen at
// start_daily; settling after UTC midnight still credits the start date.
type dailyRun struct {
	Challenge daily.Challenge
	StartedAt string
	FlightID  string
	Result    *DailyResultView
}

// DailyConditionView carries the Go-authoritative frozen challenge fields and
// display strings. GDScript renders these verbatim and never derives seeds,
// winds, targets, scores or records itself.
type DailyConditionView struct {
	Date         string  `json:"date"`
	Event        string  `json:"event"`
	EventName    string  `json:"eventName"`
	RulesVersion int     `json:"rulesVersion"`
	Seed         uint32  `json:"seed"`
	WindHead     float64 `json:"windHead"`
	WindCross    float64 `json:"windCross"`
	WindText     string  `json:"windText"`
	TargetLine   float64 `json:"targetLine,omitempty"`
	Target       float64 `json:"target"`
	TargetUnit   string  `json:"targetUnit"`
	TargetText   string  `json:"targetText"`
	Unit         string  `json:"unit"`
	LowerBetter  bool    `json:"lowerBetter"`
	RuleText     string  `json:"ruleText"`
}

// DailyOfferView is today's (UTC) challenge card plus the locally stored best.
type DailyOfferView struct {
	DailyConditionView
	BestRaw        string  `json:"bestRaw,omitempty"`
	BestPresent    bool    `json:"bestPresent"`
	BestValue      float64 `json:"bestValue,omitempty"`
	BestDisplay    string  `json:"bestDisplay"`
	BestCorrupt    bool    `json:"bestCorrupt,omitempty"`
	BestCorruptRaw string  `json:"bestCorruptRaw,omitempty"`
	Active         bool    `json:"active,omitempty"`
}

// DailyRunView is the frozen run attached to the session while a challenge is
// in progress (paper → fold → launch → flight → result).
type DailyRunView struct {
	DailyConditionView
	BestRaw     string  `json:"bestRaw,omitempty"`
	BestPresent bool    `json:"bestPresent"`
	BestValue   float64 `json:"bestValue,omitempty"`
	BestDisplay string  `json:"bestDisplay"`
	BestCorrupt bool    `json:"bestCorrupt,omitempty"`
	StartedAt   string  `json:"startedAt,omitempty"`
	FlightID    string  `json:"flightId,omitempty"`
	// FlightPending is true while an unsettled daily throw awaits settle.
	FlightPending bool             `json:"flightPending,omitempty"`
	Result        *DailyResultView `json:"result,omitempty"`
}

// DailyResultView is the settled outcome of the frozen daily run.
type DailyResultView struct {
	Date               string  `json:"date"`
	Event              string  `json:"event"`
	EventName          string  `json:"eventName"`
	Scored             bool    `json:"scored"`
	Score              float64 `json:"score"`
	Unit               string  `json:"unit"`
	ScoreDisplay       string  `json:"scoreDisplay"`
	BestRaw            string  `json:"bestRaw,omitempty"`
	BestPresent        bool    `json:"bestPresent"`
	BestValue          float64 `json:"bestValue"`
	BestDisplay        string  `json:"bestDisplay"`
	NewBest            bool    `json:"newBest"`
	Message            string  `json:"message"`
	CorruptArchivedKey string  `json:"corruptArchivedKey,omitempty"`
}

func dailyEventName(event string) string {
	switch event {
	case "distance":
		return "距离赛"
	case "duration":
		return "滞空赛"
	case "accuracy":
		return "落点精度赛"
	default:
		return event
	}
}

// formatDailyWind renders the frozen wind in the same sign convention as the
// launch sliders (tailwind positive, right crosswind positive).
func formatDailyWind(head, cross float64) string {
	var h, c string
	switch {
	case head > 0:
		h = fmt.Sprintf("顺风 %.1f m/s", head)
	case head < 0:
		h = fmt.Sprintf("逆风 %.1f m/s", -head)
	default:
		h = "无顺逆风"
	}
	switch {
	case cross > 0:
		c = fmt.Sprintf("右侧风 %.1f m/s", cross)
	case cross < 0:
		c = fmt.Sprintf("左侧风 %.1f m/s", -cross)
	default:
		c = "无侧风"
	}
	return h + " · " + c
}

func dailyConditionView(ch daily.Challenge) DailyConditionView {
	unit := daily.Unit(ch.Event)
	view := DailyConditionView{
		Date:         ch.Date,
		Event:        ch.Event,
		EventName:    dailyEventName(ch.Event),
		RulesVersion: ch.RulesVersion,
		Seed:         ch.Seed,
		WindHead:     ch.Wind.Head,
		WindCross:    ch.Wind.Cross,
		WindText:     formatDailyWind(ch.Wind.Head, ch.Wind.Cross),
		TargetLine:   ch.TargetLine,
		Unit:         unit,
		LowerBetter:  daily.IsLowerBetter(ch.Event),
	}
	switch ch.Event {
	case "accuracy":
		view.Target = ch.TargetLine
		view.TargetUnit = "m"
		view.TargetText = fmt.Sprintf("目标线 %.0f m（偏差越小越好）", ch.TargetLine)
		view.RuleText = fmt.Sprintf("落点偏差越小越好：取本次落点与 %.0f m 目标线的绝对偏差（含侧向漂移），单位 m。", ch.TargetLine)
	case "distance":
		milestone, _, milestoneLabel, worldLabel := challenge.Labels(challenge.ModeDistance)
		view.Target = milestone
		view.TargetUnit = "m"
		view.TargetText = fmt.Sprintf("历史里程碑 %s m · 世界纪录 %s m（参考）", milestoneLabel, worldLabel)
		view.RuleText = "距离越远越好：取本次投掷的落地距离，单位 m。"
	case "duration":
		milestone, _, milestoneLabel, worldLabel := challenge.Labels(challenge.ModeDuration)
		view.Target = milestone
		view.TargetUnit = "s"
		view.TargetText = fmt.Sprintf("历史里程碑 %s s · 世界纪录 %s s（参考）", milestoneLabel, worldLabel)
		view.RuleText = "滞空越久越好：取本次投掷的滞空时间，单位 s。"
	default:
		view.TargetText = "未知评分项目"
		view.RuleText = "未知评分项目"
	}
	return view
}

// dailyBest reads today's stored best without modifying anything. A corrupt
// raw value is surfaced (not treated as zero) and preserved until a valid
// candidate archives it.
func (s *Session) dailyBest(ch daily.Challenge) (raw string, present bool, value float64, display string, corrupt bool, corruptRaw string) {
	raw = s.store.Get(daily.BestKey(ch.Date))
	unit := daily.Unit(ch.Event)
	v, p, err := daily.ParseStored(raw)
	if err != nil {
		return raw, false, 0, "暂无有效纪录（原纪录损坏，原值保留）", true, raw
	}
	if !p {
		return "", false, 0, "暂无纪录", false, ""
	}
	return raw, true, v, fmt.Sprintf("%.4f %s", v, unit), false, ""
}

func (s *Session) dailyOfferView() *DailyOfferView {
	date := s.now().UTC().Format("2006-01-02")
	ch := daily.ForDate(date)
	v := &DailyOfferView{DailyConditionView: dailyConditionView(ch), Active: s.daily != nil}
	raw, present, val, disp, corrupt, craw := s.dailyBest(ch)
	v.BestRaw, v.BestPresent, v.BestValue, v.BestDisplay = raw, present, val, disp
	v.BestCorrupt, v.BestCorruptRaw = corrupt, craw
	return v
}

func (s *Session) dailyRunView() *DailyRunView {
	if s.daily == nil {
		return nil
	}
	ch := s.daily.Challenge
	v := &DailyRunView{
		DailyConditionView: dailyConditionView(ch),
		StartedAt:          s.daily.StartedAt,
		FlightID:           s.daily.FlightID,
		Result:             s.daily.Result,
	}
	raw, present, val, disp, corrupt, _ := s.dailyBest(ch)
	v.BestRaw, v.BestPresent, v.BestValue, v.BestDisplay, v.BestCorrupt = raw, present, val, disp, corrupt
	if s.lastFlight != nil && s.lastFlight.ID == s.daily.FlightID && !s.lastFlight.Settled && s.screen == ScreenFlight {
		v.FlightPending = true
	}
	return v
}

// archiveDailyCorruptKey picks a free side key that keeps the damaged raw
// record byte-for-byte for audit. It never overwrites an existing archive.
func (s *Session) archiveDailyCorruptKey(bestKey string) string {
	base := bestKey + ".corrupt"
	if s.store.Get(base) == "" {
		return base
	}
	for n := 1; n < 1000; n++ {
		cand := fmt.Sprintf("%s.%d", base, n)
		if s.store.Get(cand) == "" {
			return cand
		}
	}
	return fmt.Sprintf("%s.%d", base, s.now().UnixNano())
}

// settleDailyFlight scores one unsettled throw of the frozen daily run and
// atomically (inside the surrounding Act transaction) appends the history
// record and updates the daily best key. Non-landed or invalid flights are
// never written. It returns whether storage changed.
func (s *Session) settleDailyFlight(run *dailyRun, rec *flightRecord) (bool, error) {
	ch := run.Challenge
	unit := daily.Unit(ch.Event)
	bestRaw, bestPresent, bestVal, bestDisp, _, _ := s.dailyBest(ch)
	score, serr := daily.ScoreFor(ch, rec.Landed, rec.Distance, rec.Duration, rec.Drift)
	if serr != nil {
		msg := "未着陆或无效飞行，不计入每日挑战纪录"
		if serr != daily.ErrNotLanded {
			msg = "成绩无效，不计入每日挑战纪录：" + serr.Error()
		}
		run.Result = &DailyResultView{
			Date: ch.Date, Event: ch.Event, EventName: dailyEventName(ch.Event),
			Scored: false, Unit: unit, BestRaw: bestRaw, BestPresent: bestPresent, BestValue: bestVal, BestDisplay: bestDisp,
			Message: msg,
		}
		return false, nil
	}
	key := daily.BestKey(ch.Date)
	oldRaw := s.store.Get(key)
	_, _, oldParseErr := daily.ParseStored(oldRaw)
	stored, best, update, berr := daily.DecideBest(oldRaw, ch.Event, score)
	if berr != nil {
		return false, berr
	}
	archivedKey := ""
	if update {
		if oldRaw != "" && oldParseErr != nil {
			archivedKey = s.archiveDailyCorruptKey(key)
			if err := s.store.Set(archivedKey, oldRaw); err != nil {
				return false, fmt.Errorf("保留损坏的每日纪录失败: %w", err)
			}
		}
		if err := s.store.Set(key, stored); err != nil {
			return false, fmt.Errorf("写入每日最佳纪录失败: %w", err)
		}
	}
	h := flightToRecord(rec)
	h.DailyDate = ch.Date
	h.DailyEvent = ch.Event
	h.DailyRulesVersion = ch.RulesVersion
	h.DailyScore = score
	h.DailyNewBest = update
	s.history = append([]historyRecord{h}, s.history...)
	if len(s.history) > HistoryLimit {
		s.history = s.history[:HistoryLimit]
	}
	if err := s.saveHistory(); err != nil {
		return false, err
	}
	scoreDisp := fmt.Sprintf("%.4f %s", score, unit)
	bestDispAfter := fmt.Sprintf("%.4f %s", best, unit)
	bestRawAfter := oldRaw
	if update {
		bestRawAfter = stored
	}
	msg := fmt.Sprintf("本次 %s，未超过最佳 %s", scoreDisp, bestDispAfter)
	if update {
		msg = fmt.Sprintf("新最佳纪录 %s", bestDispAfter)
		if archivedKey != "" {
			msg = fmt.Sprintf("新最佳纪录 %s；原损坏纪录已另存为 %s", bestDispAfter, archivedKey)
		}
	}
	run.Result = &DailyResultView{
		Date: ch.Date, Event: ch.Event, EventName: dailyEventName(ch.Event),
		Scored: true, Score: score, Unit: unit, ScoreDisplay: scoreDisp,
		BestRaw: bestRawAfter, BestPresent: true, BestValue: best, BestDisplay: bestDispAfter,
		NewBest: update, Message: msg, CorruptArchivedKey: archivedKey,
	}
	if update {
		s.setNotice(msg, "good")
	} else {
		s.setNotice(msg, "info")
	}
	return true, nil
}

// startDaily freezes today's UTC challenge and enters paper selection for
// the chosen plane, resetting the workshop state for a fresh daily attempt.
func (s *Session) startDaily(planeID string) error {
	if s.screen != ScreenDaily {
		return fmt.Errorf("只能在每日挑战卡开始挑战")
	}
	info, ok := s.planeInfo(planeID)
	if !ok {
		return fmt.Errorf("未知机型: %q", planeID)
	}
	now := s.now().UTC()
	ch := daily.ForDate(now.Format("2006-01-02"))
	s.planeID = info.ID
	s.loadSteps()
	s.step = 0
	s.subOp = 0
	s.adjustments = nil
	s.trim = paper.TrimConfig{}
	s.draftHist = draft.CreateHistory()
	s.angle, s.speed = 20, 15
	s.wind, s.crosswind = ch.Wind.Head, ch.Wind.Cross
	s.lastFlight = nil
	s.cancelSettlement()
	s.daily = &dailyRun{Challenge: ch, StartedAt: now.Format(time.RFC3339Nano)}
	s.screen = ScreenPaper
	return nil
}

// leaveDaily abandons any daily run and restores neutral free-flight wind so
// free flight never inherits a frozen daily condition.
func (s *Session) leaveDaily() {
	if s.daily != nil {
		s.wind, s.crosswind = 0, 0
	}
	s.daily = nil
}

// openDaily recomputes today's challenge from the session clock and shows the
// challenge card. Any active daily run or unsettled flight is abandoned; no
// records are written.
func (s *Session) openDaily() {
	if s.lastFlight != nil && !s.lastFlight.Settled {
		s.cancelSettlement()
	}
	s.lastFlight = nil
	s.leaveDaily()
	s.screen = ScreenDaily
}

// dailyWindFrozenMessage returns the frozen wind/crosswind constraint error.
func dailyWindFrozenMessage(wantHead, wantCross float64) string {
	return fmt.Sprintf("每日挑战风场已冻结（%s），不可修改风或侧风", formatDailyWind(wantHead, wantCross))
}

// supportedDailyRulesVersions lists historical rules versions whose records
// remain valid read-only evidence. When daily.RulesVersion is bumped, keep the
// previous version here (their frozen fields are not recomputed under new rules).
var supportedDailyRulesVersions = map[int]bool{
	daily.RulesVersion: true,
}

// dailyMatchCondition validates frozen daily metadata on a loaded history
// record. Corrupt or mismatched daily fields are quarantined, never re-scored.
func validateDailyRecordFields(rec historyRecord) error {
	if rec.DailyDate == "" {
		if rec.DailyEvent != "" || rec.DailyRulesVersion != 0 || rec.DailyScore != 0 || rec.DailyNewBest {
			return fmt.Errorf("非每日记录含每日挑战字段")
		}
		return nil
	}
	if _, err := time.Parse("2006-01-02", rec.DailyDate); err != nil {
		return fmt.Errorf("每日挑战记录日期无效: %q", rec.DailyDate)
	}
	if !daily.IsLowerBetter(rec.DailyEvent) && rec.DailyEvent != "distance" && rec.DailyEvent != "duration" {
		return fmt.Errorf("每日挑战记录事件无效: %q", rec.DailyEvent)
	}
	if !game.Finite(rec.DailyScore) || rec.DailyScore < 0 {
		return fmt.Errorf("每日挑战记录成绩无效")
	}
	if rec.DailyRulesVersion <= 0 {
		return fmt.Errorf("每日挑战记录规则版本无效: %d", rec.DailyRulesVersion)
	}
	if rec.DailyRulesVersion != daily.RulesVersion {
		// Older supported rules must stay readable (do not quarantine valid
		// historical daily records merely because the rules version advanced,
		// and do not recompute/re-score their frozen result with new rules).
		if !supportedDailyRulesVersions[rec.DailyRulesVersion] {
			return fmt.Errorf("每日挑战记录规则版本不受支持: %d", rec.DailyRulesVersion)
		}
		if !rec.Landed {
			return fmt.Errorf("每日挑战记录未着陆却带有每日成绩")
		}
		return nil
	}
	expected := daily.ForDate(rec.DailyDate)
	if rec.DailyEvent != expected.Event {
		return fmt.Errorf("每日挑战记录事件与冻结日期不符")
	}
	if rec.Wind != expected.Wind.Head || rec.Crosswind != expected.Wind.Cross {
		return fmt.Errorf("每日挑战记录风场与冻结日期不符")
	}
	if !rec.Landed {
		return fmt.Errorf("每日挑战记录未着陆却带有每日成绩")
	}
	recomputed, err := daily.ScoreFor(expected, rec.Landed, rec.Distance, rec.Duration, rec.Drift)
	if err != nil {
		return fmt.Errorf("每日挑战记录飞行成绩无法按合同计分: %w", err)
	}
	if math.IsNaN(recomputed) || math.IsInf(recomputed, 0) || math.IsNaN(rec.DailyScore) || math.IsInf(rec.DailyScore, 0) {
		return fmt.Errorf("每日挑战记录分数或合同重算值非有限")
	}
	tol := 1e-9 * math.Max(1, math.Abs(recomputed))
	if math.Abs(rec.DailyScore-recomputed) > tol {
		return fmt.Errorf("每日挑战记录分数与原始飞行不一致（存储 %.12g，合同重算 %.12g）", rec.DailyScore, recomputed)
	}
	return nil
}
