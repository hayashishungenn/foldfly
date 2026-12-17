//go:build js && wasm

package main

import (
	"errors"
	"fmt"
	"strconv"

	"foldfly/internal/app"
	"foldfly/internal/game"
	"foldfly/internal/game/daily"
)

// dailySession owns one daily challenge run: the conditions frozen once at
// startDaily, the free-flight wind values restored on exit, and the best
// value actually retained in storage. A nil controller.daily means no daily
// run is active, so ownership and snapshot never drift apart.

type dailySession struct {
	ch        daily.Challenge
	prevWind  float64
	prevCross float64
	best      *float64
}

// startDaily enters a free flight under today's frozen conditions. It reads
// TodayUTC exactly once per explicit start; redraws, language switches,
// pauses, rethrows and a UTC date rollover all keep this session's snapshot.
func (c *controller) startDaily() {
	if c.stage != "flight" && !app.IsLegal(app.Stage(c.stage), app.Stage("flight")) {
		c.bridge.Publish("__foldflyIllegalStage", map[string]any{"from": c.stage, "to": "flight"})
		return
	}
	ch := daily.TodayUTC()
	prevWind, prevCross := c.wind, c.cross
	if c.daily != nil {
		prevWind, prevCross = c.daily.prevWind, c.daily.prevCross
	}
	// End the previous flight before enabling the new daily session.
	c.abandonFlight()
	c.comp = nil
	c.compRecorded = false
	c.activeChallenge = ""
	c.challengeResult = ""
	c.daily = &dailySession{ch: ch, prevWind: prevWind, prevCross: prevCross}
	c.wind, c.cross = ch.Wind.Head, ch.Wind.Cross
	c.setStage("flight")
	c.render()
}

// clearDaily ends daily ownership, restores the pre-daily free-flight winds
// and clears the daily label. Only successful explicit exits call it; the
// label follows the frozen snapshot in dailyInfoText until then.
func (c *controller) clearDaily() {
	if c.daily == nil {
		return
	}
	prevWind, prevCross := c.daily.prevWind, c.daily.prevCross
	c.daily = nil
	c.wind, c.cross = prevWind, prevCross
	c.setText("#daily-info", "")
}

// dailyLabel renders the frozen conditions of one challenge.
func (c *controller) dailyLabel(ch daily.Challenge) string {
	event := map[string]string{
		"distance": c.t("距离赛"), "duration": c.t("滞空赛"), "accuracy": c.t("精准赛"),
	}[ch.Event]
	if event == "" {
		event = ch.Event
	}
	label := fmt.Sprintf("%s · %s · %s %+.1f/%+.1fm/s",
		ch.Date, event, c.text("风", "wind"), ch.Wind.Head, ch.Wind.Cross)
	if ch.Event == "accuracy" {
		label += fmt.Sprintf(" · %s %.0fm", c.t("靶线"), ch.TargetLine)
	}
	return label
}

// dailyInfoText renders the frozen label plus the best value actually
// retained (if any). It never shows today's UTC date for an older session.
func (c *controller) dailyInfoText() string {
	if c.daily == nil {
		return ""
	}
	text := c.dailyLabel(c.daily.ch)
	if c.daily.best != nil {
		text += fmt.Sprintf(" · %s %.2f %s", c.text("今日最佳", "Today best"), *c.daily.best, daily.Unit(c.daily.ch.Event))
	}
	return text
}

// settleDailyBest scores a landed daily throw against the frozen challenge.
// Only a landed, finite, improving score is written; ties and worse throws
// keep the stored record. A failed write leaves the retained value visible
// (when one exists) and reports failure through the existing notice row.
func (c *controller) settleDailyBest(result game.Flight) {
	s := c.daily
	if s == nil {
		return
	}
	score, err := daily.ScoreFor(s.ch, result.Landed, result.Distance, result.Duration, result.Drift)
	if err != nil {
		if errors.Is(err, daily.ErrNotLanded) {
			return
		}
		c.notice = c.text("每日挑战成绩无效，未保存", "Invalid daily score; not saved")
		return
	}
	key := daily.BestKey(s.ch.Date)
	raw := c.storageGet(key)
	stored, best, update, err := daily.DecideBest(raw, s.ch.Event, score)
	if err != nil {
		c.notice = c.text("每日挑战成绩无效，未保存", "Invalid daily score; not saved")
		return
	}
	if update {
		if !c.storageSet(key, stored) {
			c.notice = c.text("每日挑战最佳保存失败：浏览器存储不可用", "Daily best save failed: browser storage unavailable")
			if previous, present, parseErr := daily.ParseStored(raw); parseErr == nil && present {
				s.best = &previous
			}
			return
		}
	}
	retained := best
	s.best = &retained
}

// dailyInfoHTML exposes the frozen daily label for the render path; with no
// active daily session it is empty, never today's date.
func (c *controller) dailyInfoHTML() string {
	if c.daily == nil {
		return ""
	}
	return c.dailyInfoText()
}

// formatDailyWind renders a frozen half-step wind value for the locked
// sliders without trailing zeros.
func formatDailyWind(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}
