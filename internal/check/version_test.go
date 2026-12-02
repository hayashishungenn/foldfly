package check

import (
	"testing"

	"foldfly/internal/aero"
	"foldfly/internal/fold"
	"foldfly/internal/game"
)

// G8 flips the Go-side authoritative constants only. Storage keys remain on
// the f5-a6 generation until the G11 atomic runtime switch (internal/game).
func TestGoVersionConstantsAreG8(t *testing.T) {
	if fold.FOLD_ENGINE_VERSION != 6 {
		t.Errorf("FOLD_ENGINE_VERSION = %d, want 6", fold.FOLD_ENGINE_VERSION)
	}
	if aero.FLIGHT_MODEL_VERSION != 7 {
		t.Errorf("FLIGHT_MODEL_VERSION = %d, want 7", aero.FLIGHT_MODEL_VERSION)
	}
}

// G11 原子运行时切换后，对外存储口径为 f6-a7 generation，与 Go 侧
// 权威常量（fold 6 / aero 7）对齐，不存在“v7 标签 + v6 物理”窗口。
func TestStorageGenerationIsG11(t *testing.T) {
	if game.CurrentFoldEngineVersion != 6 {
		t.Errorf("CurrentFoldEngineVersion = %d, want 6 since G11 switch", game.CurrentFoldEngineVersion)
	}
	if game.CurrentFlightModelVersion != 7 {
		t.Errorf("CurrentFlightModelVersion = %d, want 7 since G11 switch", game.CurrentFlightModelVersion)
	}
	if game.NextFoldEngineVersion != 6 || game.NextFlightModelVersion != 7 {
		t.Errorf("NextTags = f%d-a%d, want f6-a7 (alias of current since G11)",
			game.NextFoldEngineVersion, game.NextFlightModelVersion)
	}
	if got := game.CurrentTags().Suffix(); got != "-f6-a7" {
		t.Errorf("CurrentTags().Suffix() = %q, want %q", got, "-f6-a7")
	}
	if got := game.NextTags().Suffix(); got != "-f6-a7" {
		t.Errorf("NextTags().Suffix() = %q, want %q", got, "-f6-a7")
	}
}
