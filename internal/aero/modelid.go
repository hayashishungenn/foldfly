package aero

// ModelID names an aerodynamic model variant. Only ModelLegacyV7 may write
// scored game records; experimental models stay explicit and isolated.
type ModelID string

const (
	// ModelLegacyV7 is the frozen gameplay model corresponding to
	// FLIGHT_MODEL_VERSION 7. Its formulas and operation order are pinned by
	// the v6/v7 golden fixtures and the six calibration anchors.
	ModelLegacyV7 ModelID = "legacy-empirical-v7"
)
