// Package winds generates deterministic per-round wind fields (Mulberry32).
package winds

// SeededRandom returns a deterministic PRNG function for the given seed.
func SeededRandom(seed uint32) func() float64 {
	a := seed
	return func() float64 {
		a = (a + 0x6d2b79f5) // wraps modulo 2^32 via uint32 arithmetic
		t := uint32(uint64(a^(a>>15)) * uint64(1|a))
		t = (t + uint32(uint64(t^(t>>7))*uint64(61|t))) ^ t
		return float64(t^(t>>14)) / 4294967296
	}
}

// RoundWind is the deterministic wind locked for one competition round.
type RoundWind struct {
	Head  float64 `json:"head"`
	Cross float64 `json:"cross"`
}

// GenerateRoundWinds preserves the historical single-draw head-wind sequence
// and appends a second draw for crosswind (v5).
func GenerateRoundWinds(seed uint32, rounds int) []RoundWind {
	if rounds < 0 {
		return nil
	}
	rand := SeededRandom(seed)
	out := make([]RoundWind, 0, rounds)
	for i := 0; i < rounds; i++ {
		head := (float64(int(rand()*13)) - 6) * 0.5
		cross := (float64(int(rand()*13)) - 6) * 0.5
		out = append(out, RoundWind{Head: head, Cross: cross})
	}
	return out
}
