package aero

import (
	"foldfly/internal/fold"
	"foldfly/internal/model"
	"foldfly/internal/paperdata"
)

// FlightSummary mirrors the compact result shape in the v6 calibration fixture.
type FlightSummary struct {
	Distance float64 `json:"distance"`
	Duration float64 `json:"duration"`
	Landed   bool    `json:"landed"`
}

// CalibrationRow is a fixed physical scenario, never a reconstruction of a record throw.
type CalibrationRow struct {
	ID       string         `json:"id"`
	Metric   string         `json:"metric"`
	Target   float64        `json:"target"`
	Settings model.Throw    `json:"settings"`
	GSM      float64        `json:"gsm"`
	Result   *FlightSummary `json:"result"`
	Note     string         `json:"note"`
}

// CalibrationScenarios returns the six fixed anchor scenarios without
// results. Both the internal report and cmd/tools/calibrate consume it so the
// scenario list has a single source; targets are historical constants and are
// never fitted here.
func CalibrationScenarios() []CalibrationRow {
	return []CalibrationRow{
		{ID: "dart", Metric: "distance", Target: 15, Settings: model.Throw{Angle: 0, Speed: 20}, GSM: 80,
			Note: "水平投掷 20 m/s；任务书中等力度约 10–20 m 的中点"},
		{ID: "suzanne", Metric: "distance", Target: 69.14, Settings: model.Throw{Angle: 0, Speed: 28}, GSM: 100,
			Note: "A4 100 gsm 水平高速滑翔；几何驱动气动校准锚点"},
		{ID: "suzanne", Metric: "duration", Target: 9, Settings: model.Throw{Angle: 0, Speed: 28}, GSM: 100,
			Note: "设计者报告纪录飞行约 9 秒；与距离锚点同次投掷"},
		{ID: "mach5", Metric: "distance", Target: 88, Settings: model.Throw{Angle: 40, Speed: 28}, GSM: 100,
			Note: "工程近似机型（原机未公开）；对标 2022 年 88.31 m 历史里程碑"},
		{ID: "skyking", Metric: "duration", Target: 27.9, Settings: model.Throw{Angle: 20, Speed: 8}, GSM: 80,
			Note: "A4 80 gsm 轻柔抛投；2009 年 Sky King 27.9 s 锚点"},
		{ID: "zerofighter", Metric: "duration", Target: 29.2, Settings: model.Throw{Angle: 20, Speed: 8}, GSM: 80,
			Note: "户田拓夫 2010 年 29.2 s 历史里程碑机型（工程近似折序）"},
	}
}

// CalibrationReport derives all six anchors from folded geometry and paper mass.
// The targets are historical constants from BRIEF.md and are never fitted here.
func CalibrationReport(programs map[string][]fold.FoldStep) ([]CalibrationRow, error) {
	scenarios := CalibrationScenarios()
	sheet := paperdata.Papers[0]
	for i := range scenarios {
		row := &scenarios[i]
		program, ok := programs[row.ID]
		if !ok || len(program) == 0 {
			continue
		}
		state, err := fold.Replay(fold.Sheet{Width: sheet.Width, Height: sheet.Height}, len(program), program)
		if err != nil {
			return nil, err
		}
		aero, err := Extract(state, row.GSM)
		if err != nil {
			return nil, err
		}
		flight, err := Simulate(aero, row.Settings, DefaultSimOptions())
		if err != nil {
			return nil, err
		}
		row.Result = &FlightSummary{Distance: flight.Distance, Duration: flight.Duration, Landed: flight.Landed}
	}
	return scenarios, nil
}

// CalibrationReportAll is the canonical entry point using embedded plane data.
func CalibrationReportAll() ([]CalibrationRow, error) {
	programs, err := fold.AllPlaneSteps()
	if err != nil {
		return nil, err
	}
	return CalibrationReport(programs)
}
