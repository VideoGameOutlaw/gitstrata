package lineage

import (
	"math/rand"
	"reflect"
	"testing"
)

func sameInts(a, b []int32) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestApplyKnownEdits(t *testing.T) {
	r := Rope{{Owner: 1, N: 3}, {Owner: 2, N: 2}}
	edits := []Edit{
		{OldIndex: 1, OldCount: 2, NewCount: 1},
		{OldIndex: 5, OldCount: 0, NewCount: 2},
	}
	got, removed, err := r.Apply(edits, 9)
	if err != nil {
		t.Fatal(err)
	}
	want := Rope{{Owner: 1, N: 1}, {Owner: 9, N: 1}, {Owner: 2, N: 2}, {Owner: 9, N: 2}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	wantRemoved := Rope{{Owner: 1, N: 2}}
	if !reflect.DeepEqual(removed, wantRemoved) {
		t.Fatalf("removed %v want %v", removed, wantRemoved)
	}
}

func TestApplyEditsAtStartAndEnd(t *testing.T) {
	r := Rope{{Owner: 4, N: 4}}
	got, _, err := r.Apply([]Edit{{OldIndex: 0, OldCount: 1, NewCount: 1}, {OldIndex: 3, OldCount: 1, NewCount: 0}}, 7)
	if err != nil {
		t.Fatal(err)
	}
	want := Rope{{Owner: 7, N: 1}, {Owner: 4, N: 2}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestApplyRejectsOverlapAndOutOfRange(t *testing.T) {
	r := Rope{{Owner: 1, N: 3}}
	if _, _, err := r.Apply([]Edit{{OldIndex: 1, OldCount: 2, NewCount: 1}, {OldIndex: 2, OldCount: 1, NewCount: 1}}, 2); err == nil {
		t.Fatal("expected overlap error")
	}
	if _, _, err := r.Apply([]Edit{{OldIndex: 4, OldCount: 0, NewCount: 1}}, 2); err == nil {
		t.Fatal("expected range error")
	}
}

// TestApplyMatchesNaiveSlice performs random edits against both the RLE rope
// and a trivially correct slice model. It is the core invariant test for the
// ownership structure.
func TestApplyMatchesNaiveSlice(t *testing.T) {
	rng := rand.New(rand.NewSource(20260101))
	for iter := 0; iter < 400; iter++ {
		n := rng.Intn(60)
		owners := make([]int32, n)
		r := Rope{}
		for i := 0; i < n; i++ {
			owners[i] = int32(rng.Intn(6))
			appendRun(&r, owners[i], 1)
		}

		var edits []Edit
		pos := 0
		for pos <= n && rng.Intn(3) > 0 {
			if rng.Intn(4) == 0 && pos < n {
				pos++
				continue
			}
			maxOld := n - pos
			if maxOld < 0 {
				maxOld = 0
			}
			oldCount := 0
			if maxOld > 0 && rng.Intn(3) > 0 {
				oldCount = rng.Intn(maxOld + 1)
			}
			newCount := rng.Intn(5)
			edits = append(edits, Edit{OldIndex: pos, OldCount: oldCount, NewCount: newCount})
			pos += oldCount
			if oldCount == 0 && pos == n {
				break
			}
		}

		owner := int32(6 + rng.Intn(3))
		got, removed, err := r.Apply(edits, owner)
		if err != nil {
			t.Fatalf("iter %d: %v", iter, err)
		}

		naive := append([]int32(nil), owners...)
		var naiveRemoved []int32
		offset := 0
		for _, e := range edits {
			idx := e.OldIndex + offset
			for k := 0; k < e.OldCount; k++ {
				naiveRemoved = append(naiveRemoved, naive[idx+k])
			}
			repl := make([]int32, e.NewCount)
			for i := range repl {
				repl[i] = owner
			}
			naive = append(naive[:idx], append(repl, naive[idx+e.OldCount:]...)...)
			offset += e.NewCount - e.OldCount
		}
		if !sameInts(got.Expand(), naive) {
			t.Fatalf("iter %d edits %v\ngot  %v\nwant %v", iter, edits, got.Expand(), naive)
		}
		if !sameInts(removed.Expand(), naiveRemoved) {
			t.Fatalf("iter %d removed\ngot  %v\nwant %v", iter, removed.Expand(), naiveRemoved)
		}
		if got.Len() != len(naive) {
			t.Fatalf("iter %d length %d want %d", iter, got.Len(), len(naive))
		}
	}
}
