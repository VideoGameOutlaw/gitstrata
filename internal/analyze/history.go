package analyze

import "sort"

// history stores the layer counts of every snapshot as differences from the
// previous one. A commit touches few layers, so this takes memory proportional
// to the changes instead of commits times layers.
type history struct {
	layers  int
	ends    []int // ends[i] is the end of snapshot i in changes
	changes []countChange
}

type countChange struct {
	layer int32
	delta int32
}

// start records the first displayed state in full.
func (h *history) start(counts []int32) {
	for l, v := range counts {
		if v != 0 {
			h.changes = append(h.changes, countChange{int32(l), v})
		}
	}
}

// add closes a snapshot. For the first one, start already holds the changes.
func (h *history) add(touched, before, current []int32, first bool) {
	if !first {
		for _, l := range touched {
			if d := current[l] - before[l]; d != 0 {
				h.changes = append(h.changes, countChange{l, d})
			}
		}
	}
	h.ends = append(h.ends, len(h.changes))
	h.layers = len(current)
}

// remap renumbers layers. A negative target drops a layer, which must be empty.
func (h *history) remap(to []int, layers int) {
	for i := range h.changes {
		h.changes[i].layer = int32(to[h.changes[i].layer])
	}
	h.layers = layers
}

// EachCounts calls fn with the layer counts of every snapshot in order. The
// slice is reused between calls.
func (r *Result) EachCounts(fn func(i int, counts []int32)) {
	counts := make([]int32, r.history.layers)
	at := 0
	for i, end := range r.history.ends {
		for ; at < end; at++ {
			c := r.history.changes[at]
			counts[c.layer] += c.delta
		}
		fn(i, counts)
	}
}

// CountsAt returns the layer counts of the given snapshots.
func (r *Result) CountsAt(indices []int) [][]int32 {
	order := make([]int, len(indices))
	for i := range order {
		order[i] = i
	}
	sort.Slice(order, func(a, b int) bool { return indices[order[a]] < indices[order[b]] })
	out := make([][]int32, len(indices))
	next := 0
	r.EachCounts(func(i int, counts []int32) {
		for next < len(order) && indices[order[next]] == i {
			out[order[next]] = append([]int32(nil), counts...)
			next++
		}
	})
	return out
}

// SetCounts replaces the stored counts with the given full rows, one for each
// snapshot. It is for results that are built by hand.
func (r *Result) SetCounts(rows [][]int32) {
	r.history = history{}
	var prev []int32
	for _, row := range rows {
		touched := make([]int32, len(row))
		for i := range touched {
			touched[i] = int32(i)
		}
		if prev == nil {
			prev = make([]int32, len(row))
		}
		r.history.add(touched, prev, row, false)
		prev = row
	}
}
