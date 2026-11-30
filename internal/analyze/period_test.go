package analyze

import (
	"testing"
	"time"
)

func TestChooseInterval(t *testing.T) {
	start := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		years float64
		want  string
	}{
		{1, IntervalWeek},
		{3, IntervalMonth},
		{6, IntervalMonth},
		{10, IntervalQuarter},
		{20, IntervalQuarter},
		{100, IntervalYear},
	}
	for _, c := range cases {
		end := start.Add(time.Duration(c.years * 365.25 * 24 * float64(time.Hour)))
		if got := ChooseInterval(start, end); got != c.want {
			t.Errorf("%v years: got %s want %s", c.years, got, c.want)
		}
	}
}

func TestBucketStartAndLabel(t *testing.T) {
	tm := time.Date(2021, 5, 19, 14, 30, 0, 0, time.UTC)
	if got := BucketStart(tm, IntervalMonth); !got.Equal(time.Date(2021, 5, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("month: %v", got)
	}
	if got := BucketStart(tm, IntervalQuarter); !got.Equal(time.Date(2021, 4, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("quarter: %v", got)
	}
	if got := BucketStart(tm, IntervalYear); !got.Equal(time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("year: %v", got)
	}
	if got := BucketStart(tm, IntervalWeek); !got.Equal(time.Date(2021, 5, 17, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("week: %v", got)
	}
	if got := BucketLabel(time.Date(2021, 5, 1, 0, 0, 0, 0, time.UTC), IntervalMonth); got != "2021-05" {
		t.Fatalf("month label: %s", got)
	}
	if got := BucketLabel(time.Date(2021, 4, 1, 0, 0, 0, 0, time.UTC), IntervalQuarter); got != "2021 Q2" {
		t.Fatalf("quarter label: %s", got)
	}
	if got := BucketLabel(time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC), IntervalYear); got != "2021" {
		t.Fatalf("year label: %s", got)
	}
}

func TestPeriodsRange(t *testing.T) {
	first := time.Date(2020, 1, 15, 0, 0, 0, 0, time.UTC)
	last := time.Date(2020, 6, 20, 0, 0, 0, 0, time.UTC)
	got := Periods(first, last, IntervalMonth)
	if len(got) != 6 {
		t.Fatalf("got %d periods", len(got))
	}
	if !got[0].Equal(time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("first period %v", got[0])
	}
}

func TestLanguageAndDirectory(t *testing.T) {
	cases := map[string]string{
		"main.go":      "Go",
		"a/b/test.py":  "Python",
		"web/app.js":   "JavaScript",
		"README.md":    "Markdown",
		"Makefile":     "Make",
		"unknown.xyz":  "Other",
		"no-extension": "Other",
		"src/core.rs":  "Rust",
	}
	for path, want := range cases {
		if got := LanguageFor(path); got != want {
			t.Errorf("%s: got %s want %s", path, got, want)
		}
	}
	if got := DirectoryFor("internal/render/svg.go"); got != "internal/" {
		t.Fatalf("directory %q", got)
	}
	if got := DirectoryFor("README.md"); got != "." {
		t.Fatalf("root directory %q", got)
	}
}

func TestParseSince(t *testing.T) {
	if got, err := ParseSince("2023-04"); err != nil || !got.Equal(time.Date(2023, 4, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("got %v %v", got, err)
	}
	if got, err := ParseSince("2023"); err != nil || got.Year() != 2023 {
		t.Fatalf("got %v %v", got, err)
	}
	if _, err := ParseSince("last tuesday"); err == nil {
		t.Fatal("expected parse error")
	}
}

func TestAnonymize(t *testing.T) {
	commits := []Commit{{Author: "A", Email: "a@x"}, {Author: "B", Email: "b@x"}, {Author: "A", Email: "a@x"}}
	anonymize(commits)
	if commits[0].Author != "Author 1" || commits[1].Author != "Author 2" || commits[2].Author != "Author 1" {
		t.Fatalf("got %+v", commits)
	}
	if commits[0].Email != "" {
		t.Fatal("email should be blank")
	}
}
