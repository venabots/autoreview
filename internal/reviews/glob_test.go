package reviews

import (
	"strings"
	"testing"
	"time"
)

// A glob matches a path one segment at a time, and ** stands for any number
// of whole segments, none included. A * never crosses a slash, so
// docs/*.md does not reach docs/adr/0001.md.
func TestAGlobMatchesWholeSegmentsAndDoubleStarMatchesAnyDepth(t *testing.T) {
	cases := []struct {
		glob, path string
		want       bool
	}{
		{"docs/adr/**", "docs/adr/0001-use-go.md", true},
		{"docs/adr/**", "docs/adr/old/0001.md", true},
		{"docs/adr/**", "docs/adrs/0001.md", false},
		{"docs/*.md", "docs/guide.md", true},
		{"docs/*.md", "docs/adr/0001.md", false},
		{"**/*.md", "README.md", true},
		{"**/*.md", "packages/api/README.md", true},
		{"**/*.md", "packages/api/main.go", false},
		{"**/migrations/**", "migrations/0001.sql", true},
		{"**/migrations/**", "packages/db/migrations/0001.sql", true},
		{"**/migrations/**", "packages/db/migration.go", false},
		{"Dockerfile", "Dockerfile", true},
		{"Dockerfile", "api/Dockerfile", false},
		{"**/Dockerfile", "api/Dockerfile", true},
		{".github/workflows/*.yml", ".github/workflows/test.yml", true},
		{"a/**/b", "a/b", true},
		{"a/**/b", "a/x/y/b", true},
		{"a/**/b", "a/x/y/c", false},
	}
	for _, c := range cases {
		if got := matchGlob(c.glob, c.path); got != c.want {
			t.Errorf("matchGlob(%q, %q) = %v, want %v", c.glob, c.path, got, c.want)
		}
	}
}

// A glob that cannot match anything as written is an error when the file
// is read, not a review that silently covers nothing.
func TestAGlobThatIsNotAPlainRelativePatternIsRefused(t *testing.T) {
	for _, glob := range []string{"", "/docs/**", "docs/[", "docs//a", "../x", "docs/./a", "!"} {
		if err := checkGlob(glob); err == nil {
			t.Errorf("checkGlob(%q) took a glob it should refuse", glob)
		}
	}
	for _, glob := range []string{"docs/**", "**/*.md", "Dockerfile", "!docs/adr/**", ".github/workflows/*.yml"} {
		if err := checkGlob(glob); err != nil {
			t.Errorf("checkGlob(%q) = %v", glob, err)
		}
	}
}

// A glob with many ** segments matches in time that grows with the product
// of the glob and path lengths, never with a power of the path length.
func TestManyDoubleStarsMatchQuickly(t *testing.T) {
	glob := strings.Repeat("**/", 16) + "z"
	name := strings.Repeat("a/", 60) + "b"
	start := time.Now()
	for range 1000 {
		if matchGlob(glob, name) {
			t.Fatal("matched a path whose last segment is not z")
		}
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("1000 matches took %s", took)
	}
}
