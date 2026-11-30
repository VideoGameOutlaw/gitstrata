package analyze

import "sort"

// chronological returns a non-decreasing copy of times.
//
// First-parent order is topological, so a commit can never be older than its
// predecessor, but committer clocks can be wrong. The longest non-decreasing
// subsequence of the usable dates is kept as it is, which changes the fewest
// dates possible; every other commit takes the date of the nearest kept commit
// before it (or after it, at the start of history). A single commit dated 1970
// or 2099 therefore moves only itself.
func chronological(times []int64, usable []bool) []int64 {
	n := len(times)
	// levels[k] holds the indices at which a best run of length k+1 ends; along
	// a level the dates strictly decrease.
	var levels [][]int
	for i, t := range times {
		if !usable[i] {
			continue
		}
		k := sort.Search(len(levels), func(k int) bool { return times[levels[k][len(levels[k])-1]] > t })
		if k == len(levels) {
			levels = append(levels, nil)
		}
		levels[k] = append(levels[k], i)
	}
	out := make([]int64, n)
	if len(levels) == 0 {
		return out
	}
	// Among equally long runs take the one with the narrowest span: the earliest
	// possible end, then the latest possible predecessor at every step.
	kept := make([]bool, n)
	top := levels[len(levels)-1]
	first := top[len(top)-1]
	kept[first] = true
	for k := len(levels) - 2; k >= 0; k-- {
		l := levels[k]
		first = l[sort.Search(len(l), func(j int) bool { return times[l[j]] <= times[first] })]
		kept[first] = true
	}
	last := times[first]
	for i := range out {
		if kept[i] {
			last = times[i]
		}
		out[i] = last
	}
	return out
}
