package gqlread

import "testing"

// round2 is Python's round(x, 2), the rounding of the REST routes: the exact value of the float rounded, an exact tie
// to the even digit. The wanted values are what Python 3 gives.
func TestRound2IsPythonRound(t *testing.T) {
	cases := []struct{ x, want float64 }{
		{3.125, 3.12},   // exact tie: to even
		{15.625, 15.62}, // exact tie: to even
		{0.125, 0.12},   // exact tie: to even
		{0.375, 0.38},   // exact tie: to even, up this time
		{0.015, 0.01},   // the float is under 0.015, though 0.015*100 is 1.5
		{2.675, 2.67},   // the float is under 2.675
		{1.005, 1.0},    // the float is under 1.005
		{123456789.125, 123456789.12},
		{98765.435, 98765.43},
		{12.5, 12.5},
		{0, 0},
		{1.0 / 3 * 100, 33.33},
		{2.0 / 3 * 100, 66.67},
	}
	for _, c := range cases {
		if got := round2(c.x); got != c.want {
			t.Errorf("round2(%v) = %v, want %v", c.x, got, c.want)
		}
	}
}
