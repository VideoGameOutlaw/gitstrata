package analyze

import (
	"fmt"
	"math"
	"sort"
	"time"
)

// Interval names accepted by --interval.
const (
	IntervalAuto    = "auto"
	IntervalWeek    = "week"
	IntervalMonth   = "month"
	IntervalQuarter = "quarter"
	IntervalYear    = "year"
)

var intervalOrder = []string{IntervalWeek, IntervalMonth, IntervalQuarter, IntervalYear}

func validInterval(s string) bool {
	if s == IntervalAuto {
		return true
	}
	for _, v := range intervalOrder {
		if s == v {
			return true
		}
	}
	return false
}

// ChooseInterval picks the finest calendar interval that yields roughly
// 40-120 layers, preferring values near 80. If no interval lands in that range
// it picks the closest one.
func ChooseInterval(first, last time.Time) string {
	if first.IsZero() || last.Before(first) {
		return IntervalMonth
	}
	span := last.Sub(first)
	best, bestDist := IntervalMonth, math.MaxFloat64
	for _, iv := range intervalOrder {
		est := span.Seconds() / intervalSeconds(iv)
		n := int(est) + 1
		target := 80.0
		dist := math.Abs(float64(n) - target)
		inRange := n >= 40 && n <= 120
		if inRange {
			// Prefer any in-range interval over an out-of-range one.
			dist -= 1000
		}
		if dist < bestDist {
			best, bestDist = iv, dist
		}
	}
	return best
}

func intervalSeconds(iv string) float64 {
	switch iv {
	case IntervalWeek:
		return 7 * 86400
	case IntervalQuarter:
		return 91.3125 * 86400
	case IntervalYear:
		return 365.25 * 86400
	default:
		return 30.4375 * 86400
	}
}

// BucketStart returns the UTC start of the calendar interval containing t.
func BucketStart(t time.Time, interval string) time.Time {
	t = t.UTC()
	y, m, d := t.Date()
	day := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	switch interval {
	case IntervalWeek:
		wd := int(day.Weekday())
		if wd == 0 {
			wd = 7
		}
		return day.AddDate(0, 0, -(wd - 1))
	case IntervalQuarter:
		qm := ((int(m)-1)/3)*3 + 1
		return time.Date(y, time.Month(qm), 1, 0, 0, 0, 0, time.UTC)
	case IntervalYear:
		return time.Date(y, 1, 1, 0, 0, 0, 0, time.UTC)
	default:
		return time.Date(y, m, 1, 0, 0, 0, 0, time.UTC)
	}
}

// BucketLabel formats a bucket for the legend and terminal output.
func BucketLabel(start time.Time, interval string) string {
	switch interval {
	case IntervalWeek:
		y, w := start.ISOWeek()
		return fmt.Sprintf("%d-W%02d", y, w)
	case IntervalQuarter:
		return fmt.Sprintf("%d Q%d", start.Year(), (int(start.Month())-1)/3+1)
	case IntervalYear:
		return fmt.Sprintf("%d", start.Year())
	default:
		return start.Format("2006-01")
	}
}

// Periods returns the sorted unique bucket starts between first and last.
func Periods(first, last time.Time, interval string) []time.Time {
	if first.IsZero() || last.Before(first) {
		return nil
	}
	start := BucketStart(first, interval)
	end := BucketStart(last, interval)
	seen := make(map[int64]time.Time)
	for t := start; !t.After(end); t = nextBucket(t, interval) {
		seen[t.Unix()] = t
	}
	out := make([]time.Time, 0, len(seen))
	for _, t := range seen {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Before(out[j]) })
	return out
}

func nextBucket(t time.Time, interval string) time.Time {
	switch interval {
	case IntervalWeek:
		return t.AddDate(0, 0, 7)
	case IntervalQuarter:
		return t.AddDate(0, 3, 0)
	case IntervalYear:
		return t.AddDate(1, 0, 0)
	default:
		return t.AddDate(0, 1, 0)
	}
}
