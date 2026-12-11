//go:build js && wasm

package main

import (
	"fmt"
	"strings"

	"foldfly/internal/game/daily"
)

// Daily challenge (taskbook E04): UTC date + rules version freeze the
// seed, event and winds for every local player that day. It is a free-flight
// session under locked winds (not an official match), and its best score
// lives under its own storage key so it never mixes with PB/ghost/career.

// startDaily enters a free flight under today's frozen conditions.
func (c *controller) startDaily() {
	ch := daily.TodayUTC()
	c.dailyActive = true
	c.comp = nil
	c.compRecorded = false
	c.activeChallenge = ""
	c.abandonFlight()
	c.wind, c.cross = ch.Wind.Head, ch.Wind.Cross
	c.setText("#daily-info", c.dailyLabel(ch))
	c.setStage("flight")
	c.render()
}

// dailyLabel renders today's frozen conditions for the flight page.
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

// recordDailyBest persists today's best under the daily key only. Scores
// are local facts; this never claims a global leaderboard.
func (c *controller) recordDailyBest(score float64, date string) {
	if !c.dailyActive || date == "" || score != score { // NaN guard without math import churn
		return
	}
	key := "foldfly-daily-best-" + date
	best := 0.0
	if raw := c.storageGet(key); raw != "" {
		fmt.Sscan(raw, &best)
	}
	if best == 0 || score > best {
		c.storageSet(key, fmt.Sprintf("%.4f", score))
	}
}

// dailyInfoHTML exposes today's label for the render path.
func (c *controller) dailyInfoHTML() string {
	if !c.dailyActive {
		ch := daily.TodayUTC()
		return c.dailyLabel(ch)
	}
	return strings.TrimSpace(c.dailyLabel(daily.TodayUTC()))
}
