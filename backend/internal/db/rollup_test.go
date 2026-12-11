package db

import "testing"

func TestSecondsToMinutesRoundsApproximateDurations(t *testing.T) {
	t.Parallel()

	tests := []struct {
		seconds int64
		want    int
	}{
		{seconds: 0, want: 0},
		{seconds: 10, want: 0},
		{seconds: 30, want: 1},
		{seconds: 60, want: 1},
		{seconds: 90, want: 2},
	}

	for _, tt := range tests {
		if got := secondsToMinutes(tt.seconds); got != tt.want {
			t.Fatalf("secondsToMinutes(%d) = %d, want %d", tt.seconds, got, tt.want)
		}
	}
}
