package game

// Throw is the deterministic launch input shared by competition, career and
// playback. It does not depend on the aero engine.
type Throw struct {
	Angle     float64 `json:"angle"`
	Speed     float64 `json:"speed"`
	Wind      float64 `json:"wind"`
	Crosswind float64 `json:"crosswind,omitempty"`
}

// Sample is one telemetry frame. Optional channels are pointers so decoders can
// distinguish "absent in an old archive" from a genuine zero value.
type Sample struct {
	T        float64  `json:"t"`
	X        float64  `json:"x"`
	Y        float64  `json:"y"`
	Pitch    float64  `json:"pitch"`
	Z        *float64 `json:"z,omitempty"`
	Psi      *float64 `json:"psi,omitempty"`
	Phi      *float64 `json:"phi,omitempty"`
	VX       *float64 `json:"vx,omitempty"`
	VY       *float64 `json:"vy,omitempty"`
	VZ       *float64 `json:"vz,omitempty"`
	Alpha    *float64 `json:"alpha,omitempty"`
	Beta     *float64 `json:"beta,omitempty"`
	AirSpeed *float64 `json:"airSpeed,omitempty"`
	Q        *float64 `json:"q,omitempty"`
	CL       *float64 `json:"cl,omitempty"`
	CD       *float64 `json:"cd,omitempty"`
	AX       *float64 `json:"ax,omitempty"`
	AY       *float64 `json:"ay,omitempty"`
	AZ       *float64 `json:"az,omitempty"`
}

// Flight is the injected, engine-agnostic flight result consumed by game
// rules. Producers (the aero package at G8+) fill it; game logic never computes
// aerodynamics itself.
type Flight struct {
	Distance float64  `json:"distance"`
	Duration float64  `json:"duration"`
	Height   float64  `json:"height"`
	Landed   bool     `json:"landed"`
	Drift    float64  `json:"drift,omitempty"`
	Samples  []Sample `json:"samples"`
}

// Result is the small settled-score projection used by share links.
type Result struct {
	Distance float64 `json:"distance"`
	Duration float64 `json:"duration"`
	Height   float64 `json:"height"`
}
