// Package lineage stores line ownership as run-length encoded intervals.
//
// A Rope is a compressed vector of line owners. Adjacent lines with the same
// owner are kept in one Run, so editing a file costs time proportional to the
// number of runs touched, not the number of lines. The ownership of every
// line is fixed at the moment the line is introduced; deleting a line removes
// that owner's claim.
package lineage

import (
	"errors"
	"fmt"
	"sort"
)

// Run is a maximal sequence of N consecutive lines owned by Owner.
type Run struct {
	Owner int32
	N     int32
}

// Rope is a run-length encoded line-ownership vector.
type Rope []Run

// Edit replaces OldCount lines at OldIndex with NewCount lines. New lines take
// the owner supplied to Apply. OldIndex is zero based. Edits must refer to the
// original (pre-edit) rope and must not overlap.
type Edit struct {
	OldIndex int
	OldCount int
	NewCount int
}

// Len returns the number of lines represented by the rope.
func (r Rope) Len() int {
	n := 0
	for _, run := range r {
		n += int(run.N)
	}
	return n
}

// At returns the owner of line i.
func (r Rope) At(i int) (int32, bool) {
	if i < 0 {
		return 0, false
	}
	for _, run := range r {
		n := int(run.N)
		if i < n {
			return run.Owner, true
		}
		i -= n
	}
	return 0, false
}

// Expand materialises the rope as one owner per line. It is intended for
// tests, small summaries, and the final ownership comparison.
func (r Rope) Expand() []int32 {
	out := make([]int32, 0, r.Len())
	for _, run := range r {
		for i := int32(0); i < run.N; i++ {
			out = append(out, run.Owner)
		}
	}
	return out
}

// Clone returns an independent copy.
func (r Rope) Clone() Rope {
	out := make(Rope, len(r))
	copy(out, r)
	return out
}

// Apply replaces the edited ranges, assigns owner to inserted lines, and
// returns the new rope plus the runs that were removed. The removed runs can
// be used to decrement aggregate counts without scanning the whole rope.
func (r Rope) Apply(edits []Edit, owner int32) (Rope, Rope, error) {
	if len(edits) == 0 {
		return r.Clone(), nil, nil
	}
	edits = append([]Edit(nil), edits...)
	sort.SliceStable(edits, func(i, j int) bool {
		return edits[i].OldIndex < edits[j].OldIndex
	})

	total := r.Len()
	lastEnd := 0
	for _, e := range edits {
		if e.OldIndex < 0 || e.OldCount < 0 || e.NewCount < 0 {
			return nil, nil, fmt.Errorf("negative edit: %+v", e)
		}
		if e.OldIndex < lastEnd {
			return nil, nil, errors.New("overlapping edits")
		}
		if e.OldIndex+e.OldCount > total {
			return nil, nil, fmt.Errorf("edit %+v outside rope of %d lines", e, total)
		}
		lastEnd = e.OldIndex + e.OldCount
	}

	out := make(Rope, 0, len(r)+len(edits))
	removed := make(Rope, 0, len(edits))
	pos, ri, off := 0, 0, 0

	var copyTo func(to int, dst *Rope)
	copyTo = func(to int, dst *Rope) {
		for pos < to {
			run := r[ri]
			avail := int(run.N) - off
			take := to - pos
			if take > avail {
				take = avail
			}
			appendRun(dst, run.Owner, int32(take))
			pos += take
			off += take
			if off == int(run.N) {
				ri++
				off = 0
			}
		}
	}

	for _, e := range edits {
		copyTo(e.OldIndex, &out)
		copyTo(e.OldIndex+e.OldCount, &removed)
		if e.NewCount > 0 {
			appendRun(&out, owner, int32(e.NewCount))
		}
	}
	copyTo(total, &out)
	return out, removed, nil
}

// ReplaceAll swaps every owner for the supplied owner. It is used when a file
// is reclassified (for example a path leaves an excluded set).
func (r Rope) ReplaceAll(owner int32) Rope {
	out := make(Rope, 0, len(r))
	for _, run := range r {
		appendRun(&out, owner, run.N)
	}
	return out
}

func appendRun(dst *Rope, owner int32, n int32) {
	if n <= 0 {
		return
	}
	if k := len(*dst); k > 0 && (*dst)[k-1].Owner == owner {
		(*dst)[k-1].N += n
		return
	}
	*dst = append(*dst, Run{Owner: owner, N: n})
}

// TotalByOwner returns the number of lines per owner in the rope.
func (r Rope) TotalByOwner() map[int32]int {
	out := make(map[int32]int)
	for _, run := range r {
		out[run.Owner] += int(run.N)
	}
	return out
}
