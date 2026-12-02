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

// G11 原子运行时切换前，对外存储口径必须停在 f5-a6 generation。
// Go 侧权威常量已在 G8 翻到 6/7，但 game.CurrentTags 是排名/分享的唯一
// 可比口径；提前翻转会构成“v7 标签 + v6 物理”（或反之）。切换时必须与
// internal/game 的 TagCurrent/TagNext、-f6-a7 后缀测试同批修改。
func TestStorageGenerationStillG10(t *testing.T) {
	if game.CurrentFoldEngineVersion != 5 {
		t.Errorf("CurrentFoldEngineVersion = %d, want 5 until G11 switch", game.CurrentFoldEngineVersion)
	}
	if game.CurrentFlightModelVersion != 6 {
		t.Errorf("CurrentFlightModelVersion = %d, want 6 until G11 switch", game.CurrentFlightModelVersion)
	}
	if game.NextFoldEngineVersion != 6 || game.NextFlightModelVersion != 7 {
		t.Errorf("NextTags = f%d-a%d, want f6-a7 (read-only until G11 switch)",
			game.NextFoldEngineVersion, game.NextFlightModelVersion)
	}
	if got := game.CurrentTags().Suffix(); got != "-f5-a6" {
		t.Errorf("CurrentTags().Suffix() = %q, want %q", got, "-f5-a6")
	}
	if got := game.NextTags().Suffix(); got != "-f6-a7" {
		t.Errorf("NextTags().Suffix() = %q, want %q", got, "-f6-a7")
	}
}
