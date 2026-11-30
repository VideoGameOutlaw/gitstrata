package analyze

import "testing"

func TestMatcher(t *testing.T) {
	cases := []struct {
		pattern string
		path    string
		want    bool
	}{
		{"*.go", "main.go", true},
		{"*.go", "cmd/main.go", true},
		{"*.go", "main.js", false},
		{"cmd/*.go", "cmd/main.go", true},
		{"cmd/*.go", "cmd/sub/main.go", false},
		{"cmd/**", "cmd/sub/main.go", true},
		{"cmd/**", "cmd/main.go", true},
		{"cmd/**", "cmdish/main.go", false},
		{"**/*.go", "main.go", true},
		{"**/*.go", "a/b/main.go", true},
		{"**/*.go", "a/b/main.js", false},
		{"src/?ain.go", "src/main.go", true},
		{"src/?ain.go", "src/mmain.go", false},
		{"[a-c].txt", "b.txt", true},
		{"[a-c].txt", "d.txt", false},
		{"[!a].txt", "b.txt", true},
		{"[!a].txt", "a.txt", false},
		{`\*.txt`, "*.txt", true},
		{`\*.txt`, "a.txt", false},
		{"docs/", "docs/guide.md", true},
		{"docs/", "docsx/guide.md", false},
		{"vendor/**", "vendor/x/y.go", true},
		{"vendor/**", "src/vendor.go", false},
		{"foo/bar", "foo/bar", true},
		{"foo/bar", "x/foo/bar", false},
		{"/foo", "foo", true},
		{"/foo", "bar/foo", false},
	}
	for _, c := range cases {
		m, err := CompileMatcher([]string{c.pattern})
		if err != nil {
			t.Fatalf("%q: %v", c.pattern, err)
		}
		if got := m.Match(c.path); got != c.want {
			t.Errorf("pattern %q path %q: got %v want %v", c.pattern, c.path, got, c.want)
		}
	}
}

func TestMatcherMultipleAndErrors(t *testing.T) {
	m, err := CompileMatcher([]string{"*.min.js", "vendor/**"})
	if err != nil {
		t.Fatal(err)
	}
	if !m.Match("x/y.min.js") || !m.Match("vendor/lib.go") || m.Match("src/lib.go") {
		t.Fatal("multiple patterns failed")
	}
	if _, err := CompileMatcher([]string{"[abc"}); err == nil {
		t.Fatal("expected invalid class error")
	}
	if _, err := CompileMatcher([]string{""}); err == nil {
		t.Fatal("expected empty pattern error")
	}
}
