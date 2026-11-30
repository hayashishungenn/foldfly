package aero

import (
	"math"

	"foldfly/internal/model"
)

func sign(v float64) float64 {
	if v > 0 {
		return 1
	}
	if v < 0 {
		return -1
	}
	return 0
}

// Coefficients is the low-angle finite-wing model with a separated-flow regime.
func Coefficients(alpha float64, a model.Aero, speed float64, dragModel string) (float64, float64) {
	wrapped := math.Atan2(math.Sin(alpha), math.Cos(alpha))
	absolute := math.Abs(wrapped)
	back := absolute > math.Pi/2
	incidence := absolute
	if back {
		incidence = math.Pi - absolute
	}
	transition := (1 - math.Tanh((incidence-14*math.Pi/180)/(6*math.Pi/180))) / 2
	slope := 2 * math.Pi * a.AspectRatio / (a.AspectRatio + 2)
	separatedSlope := 2 * .95 * (slope / 5.2)
	transitionAtZero := (1 - math.Tanh((-14*math.Pi/180)/(6*math.Pi/180))) / 2
	attachedSlope := (slope - (1-transitionAtZero)*separatedSlope) / transitionAtZero
	attached := attachedSlope * math.Sin(incidence)
	separated := .95 * (slope / 5.2) * math.Sin(2*incidence)
	magnitude := transition*attached + (1-transition)*separated
	backSign := 1.0
	if back {
		backSign = -1
	}
	cl := sign(wrapped) * backSign * magnitude
	var cd0 float64
	if dragModel == "skin-friction" {
		cd0 = SkinFrictionCoefficient(a, speed)
	} else {
		cd0 = .025 + .01*(a.Span*a.Chord/a.WingArea)
	}
	induced := cl * cl / (math.Pi * a.AspectRatio * .8)
	form := (1 - transition) * 1.9 * math.Sin(incidence) * math.Sin(incidence)
	return cl, cd0 + induced + form
}

// SkinFrictionCoefficient is the experimental lower bound (no form/interference drag).
func SkinFrictionCoefficient(a model.Aero, speed float64) float64 {
	cf := func(length float64) float64 {
		reynolds := math.Abs(speed) * length / SKIN_FRICTION_VISCOSITY
		if reynolds < 1 {
			reynolds = 1
		}
		return 1.328 / math.Sqrt(reynolds)
	}
	bodyWetted := 2 * a.BodySideArea
	wingWetted := a.WettedArea - bodyWetted
	if wingWetted < 0 {
		wingWetted = 0
	}
	bodyDrag := 0.0
	if bodyWetted != 0 && a.BodyFrictionChord > 0 {
		bodyDrag = bodyWetted * cf(a.BodyFrictionChord)
	}
	return (wingWetted*cf(a.FrictionChord) + bodyDrag) / a.WingArea
}

// PitchAcceleration is the distributed-lift moment about the mass centre.
func PitchAcceleration(alpha, omega, speed float64, a model.Aero, dragModel string, heightMoment bool, forceScale model.ForceScale) float64 {
	if speed <= 1e-6 {
		return 0
	}
	cl, cd := Coefficients(alpha, a, speed, dragModel)
	slope := 2 * math.Pi * a.AspectRatio / (a.AspectRatio + 2)
	clE := cl * forceScale.Lift
	cdE := cd * forceScale.Drag
	pressureY := a.WingCentroid.Y + (a.AerodynamicCenter.Y-a.WingCentroid.Y)*math.Cos(alpha)
	lever := pressureY - a.CG.Y
	dynamicPressure := .5 * AIR_DENSITY * speed * speed * a.WingArea
	dampingArm := a.WingPitchSecondMoment
	normal := clE*math.Cos(alpha) + cdE*math.Sin(alpha)
	axial := cdE*math.Cos(alpha) - clE*math.Sin(alpha)
	extra := 0.0
	if heightMoment {
		extra = axial * a.CGDepth
	}
	moment := dynamicPressure * (-normal*lever - slope*omega*dampingArm/speed + extra)
	return moment / a.PitchInertia
}
