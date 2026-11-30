package playback_test

import (
	"testing"

	"foldfly/internal/game"
	"foldfly/internal/game/playback"
)

func TestPlaybackInterpolation(t *testing.T) {
	f := game.Flight{
		Distance: 8, Duration: 2, Height: 4, Landed: true,
		Samples: []game.Sample{
			{T: 0, X: 0, Y: 0, Pitch: 0},
			{T: 1, X: 4, Y: 3, Pitch: 0.5},
			{T: 2, X: 8, Y: 0, Pitch: 1},
		},
	}
	frame := playback.Playback(f, 0.5)
	if frame.Finished || frame.Sample.X != 2 || frame.Sample.Y != 1.5 || frame.Height != 1.5 {
		t.Fatalf("interpolated frame wrong: %+v", frame)
	}
	end := playback.Playback(f, 99)
	if !end.Finished || end.Height != f.Height || end.Sample.X != 8 {
		t.Fatalf("finished frame wrong: %+v", end)
	}
	if got := playback.AirSpeedAt(f.Samples, 1, 1); got < 0 || got > 10 {
		t.Fatalf("air speed = %v", got)
	}
}
