package analyze

import (
	"math"
	"testing"
)

func day(n float64) int64 { return int64(n * 86400) }

func TestKaplanMeierHandExample(t *testing.T) {
	events := map[int64]int{day(1): 2, day(2): 1}
	censored := map[int64]int{day(2): 1, day(3): 1, day(4): 1}
	km := KaplanMeier(events, censored)
	if km.Total != 6 || km.Events != 3 || km.Censored != 3 {
		t.Fatalf("counts: %+v", km)
	}
	if math.Abs(km.HalfLifeDays-2) > 1e-9 {
		t.Fatalf("half life %v want 2", km.HalfLifeDays)
	}
	if math.Abs(km.SurvivalAtEnd-0.5) > 1e-9 {
		t.Fatalf("survival %v want .5", km.SurvivalAtEnd)
	}
	if km.IsCensored {
		t.Fatalf("half life should be observed: %+v", km)
	}
}

func TestKaplanMeierNeverReachesHalf(t *testing.T) {
	censored := map[int64]int{day(1): 2, day(2): 3}
	km := KaplanMeier(nil, censored)
	if !km.IsCensored || km.HalfLifeDays != 0 {
		t.Fatalf("expected censored half life: %+v", km)
	}
	if math.Abs(km.AtLeastDays-2) > 1e-9 {
		t.Fatalf("at least %v want 2", km.AtLeastDays)
	}
	if math.Abs(km.SurvivalAtEnd-1) > 1e-9 {
		t.Fatalf("survival %v want 1", km.SurvivalAtEnd)
	}
}

func TestKaplanMeierTieCensoring(t *testing.T) {
	// Four lines: two die at day 1, one is censored at day 1, one dies at
	// day 2. At day 1, all four are at risk: S = 0.5, so half life is 1.
	events := map[int64]int{day(1): 2, day(2): 1}
	censored := map[int64]int{day(1): 1}
	km := KaplanMeier(events, censored)
	if math.Abs(km.HalfLifeDays-1) > 1e-9 {
		t.Fatalf("half life %v want 1", km.HalfLifeDays)
	}
}

func TestKaplanMeierEmpty(t *testing.T) {
	km := KaplanMeier(nil, nil)
	if km.Total != 0 || !km.IsCensored {
		t.Fatalf("empty: %+v", km)
	}
}

// 24 lines, 12 deaths on distinct days: survival is exactly one half on day 12,
// which the running product rounds to just above it.
func TestKaplanMeierExactHalf(t *testing.T) {
	events := map[int64]int{}
	for d := 1; d <= 12; d++ {
		events[day(float64(d))] = 1
	}
	km := KaplanMeier(events, map[int64]int{day(100): 12})
	if km.IsCensored || km.HalfLifeDays != 12 {
		t.Fatalf("%+v", km)
	}
}
