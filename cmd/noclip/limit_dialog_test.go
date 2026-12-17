package main

import "testing"

func TestSliderSteps(t *testing.T) {
	for _, row := range []struct {
		steps            []int
		ceiling, initial int
	}{{countSteps, maxFiles, 32}, {sizeSteps, maxMiB, 64}} {
		p := row.steps
		if p[0] != 1 || p[len(p)-1] != row.ceiling || p[stepIndex(p, row.initial)] != row.initial {
			t.Fatal("incorrect defaults or bounds")
		}
		for i, n := range p {
			if (i > 0 && p[i-1] >= n) || stepIndex(p, n) != i {
				t.Fatal("bad step", i, n)
			}
		}
	}
	for _, s := range []string{"-1", "0", "3.2", "", "1025", "12개"} {
		if parseLimits(s, "1").valid() {
			t.Fatal("count", s)
		}
	}
	if parseLimits("1", "1048577").valid() || parseLimits("100", "2048") != (limits{100, 2048, 0}) {
		t.Fatal("invalid limits")
	}
}
