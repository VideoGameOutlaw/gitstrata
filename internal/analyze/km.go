package analyze

import "sort"

// KM is a Kaplan-Meier summary for line lifetimes. Durations are measured in
// seconds from the commit that deposited a line to the commit that removed it,
// or to the repository head for lines that still survive (right censoring).
type KM struct {
	Total          int
	Events         int
	Censored       int
	HalfLifeDays   float64
	AtLeastDays    float64
	IsCensored     bool
	SurvivalAtEnd  float64
	ObservationDay float64
}

// KaplanMeier builds the product-limit estimate. Censored observations remain
// at risk at their censoring time, which is the conventional treatment when
// censoring and events can share a time.
func KaplanMeier(events, censored map[int64]int) KM {
	res := KM{}
	timeSet := make(map[int64]struct{}, len(events)+len(censored))
	for t, n := range events {
		res.Events += n
		res.Total += n
		timeSet[t] = struct{}{}
	}
	for t, n := range censored {
		res.Censored += n
		res.Total += n
		timeSet[t] = struct{}{}
	}
	if res.Total == 0 {
		res.IsCensored = true
		return res
	}
	times := make([]int64, 0, len(timeSet))
	for t := range timeSet {
		times = append(times, t)
	}
	sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })

	atRisk := res.Total
	survival := 1.0
	found := false
	for _, t := range times {
		d := events[t]
		c := censored[t]
		if atRisk <= 0 {
			break
		}
		if d > 0 {
			survival *= 1 - float64(d)/float64(atRisk)
			if !found && survival <= 0.5+1e-9 { // the product is rounded
				res.HalfLifeDays = float64(t) / 86400.0
				found = true
			}
		}
		atRisk -= d + c
		if days := float64(t) / 86400.0; days > res.ObservationDay {
			res.ObservationDay = days
		}
	}
	res.SurvivalAtEnd = survival
	if !found {
		res.IsCensored = true
		res.AtLeastDays = res.ObservationDay
	}
	return res
}
