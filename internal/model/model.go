// Package model holds zero-dependency shared contracts for FoldFly.
package model

// Shared physical constants (single source so the 2D solver, the 6DOF
// experiment and tooling can never drift apart numerically). Values are
// frozen gameplay口径 (v7), not user-tunable.
const (
	Gravity               = 9.81
	AirDensity            = 1.225
	AirKinematicViscosity = 1.511e-5
	SkinFrictionViscosity = 1.5e-5
)

// Point is a 2D sheet coordinate in metres.
type Point struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Polygon is a closed ring without the repeated first point.
type Polygon []Point

// FoldStep is one fold instruction; labels are presentation-only and excluded from signatures.
type FoldStep struct {
	A           Point   `json:"a"`
	B           Point   `json:"b"`
	Kind        string  `json:"kind"`
	Layer       string  `json:"layer,omitempty"`
	Region      []Point `json:"region,omitempty"`
	Open        bool    `json:"open,omitempty"`
	OpenRoot    bool    `json:"openRoot,omitempty"`
	TuckUnder   bool    `json:"tuckUnder,omitempty"`
	Flip        bool    `json:"flip,omitempty"`
	Title       string  `json:"title,omitempty"`
	Description string  `json:"description,omitempty"`
}

// Aero is the geometry-derived aerodynamic extraction (18 fields / 21 scalars).
type Aero struct {
	Mass                  float64 `json:"mass"`
	CG                    Point   `json:"cg"`
	Span                  float64 `json:"span"`
	WingArea              float64 `json:"wingArea"`
	AspectRatio           float64 `json:"aspectRatio"`
	Chord                 float64 `json:"chord"`
	WettedArea            float64 `json:"wettedArea"`
	NoseY                 float64 `json:"noseY"`
	AerodynamicCenter     Point   `json:"aerodynamicCenter"`
	WingCentroid          Point   `json:"wingCentroid"`
	CGDepth               float64 `json:"cgDepth"`
	PitchInertia          float64 `json:"pitchInertia"`
	WingPitchSecondMoment float64 `json:"wingPitchSecondMoment"`
	FrictionChord         float64 `json:"frictionChord"`
	BodySideArea          float64 `json:"bodySideArea"`
	BodyFrictionChord     float64 `json:"bodyFrictionChord"`
	KeelAftArea           float64 `json:"keelAftArea"`
	KeelAftLever          float64 `json:"keelAftLever"`
}

// AeroMetrics are derived presentation values, never calibration inputs.
type AeroMetrics struct {
	StaticMargin      float64 `json:"staticMargin"`
	WingLoading       float64 `json:"wingLoading"`
	Fullness          float64 `json:"fullness"`
	Slenderness       float64 `json:"slenderness"`
	KeelRatio         float64 `json:"keelRatio"`
	KeelDepth         float64 `json:"keelDepth"`
	NominalGlideSpeed float64 `json:"nominalGlideSpeed"`
}

// ForceScale mirrors the legacy quality channel scaling (1,1 by default).
type ForceScale struct {
	Lift float64 `json:"lift"`
	Drag float64 `json:"drag"`
}

// Throw is the deterministic launch input.
type Throw struct {
	Angle     float64 `json:"angle"`
	Speed     float64 `json:"speed"`
	Wind      float64 `json:"wind"`
	Crosswind float64 `json:"crosswind,omitempty"`
}

// Sample is the legacy 19-field projected telemetry used by golden hashes.
type Sample struct {
	T        float64 `json:"t"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	Pitch    float64 `json:"pitch"`
	Z        float64 `json:"z"`
	Psi      float64 `json:"psi"`
	Phi      float64 `json:"phi"`
	VX       float64 `json:"vx"`
	VY       float64 `json:"vy"`
	VZ       float64 `json:"vz"`
	Alpha    float64 `json:"alpha"`
	Beta     float64 `json:"beta"`
	AirSpeed float64 `json:"airSpeed"`
	Q        float64 `json:"q"`
	CL       float64 `json:"cl"`
	CD       float64 `json:"cd"`
	AX       float64 `json:"ax"`
	AY       float64 `json:"ay"`
	AZ       float64 `json:"az"`
}
