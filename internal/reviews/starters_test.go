package reviews

import (
	"os"
	"path/filepath"
	"testing"
)

// starters reads the reviews in docs/reviews that the README tells a
// repository to copy.
func starters(t *testing.T) []Review {
	t.Helper()
	dir := filepath.Join("..", "..", "docs", "reviews")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var set []Review
	for _, entry := range entries {
		raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		r, err := Parse(entry.Name(), raw)
		if err != nil {
			t.Fatalf("the starter %s: %v", entry.Name(), err)
		}
		set = append(set, r)
	}
	return set
}

// The starters are copied as they are, so they must read, and no two of
// them may cover one PR: that is an error that holds every such PR's
// approval.
func TestTheStarterReviewsPickOneReviewForEachKindOfPR(t *testing.T) {
	set := starters(t)
	if len(set) != 4 {
		t.Fatalf("%d starters, want adr, docs, infra and migration", len(set))
	}
	cases := []struct {
		changed []string
		want    string
	}{
		{[]string{"docs/adr/0007-queue.md"}, "adr"},
		{[]string{"docs/decisions/0002.md", "docs/adr/0001.md"}, "adr"},
		{[]string{"README.md", "docs/guide/setup.md"}, "docs"},
		{[]string{"packages/api/README.md"}, "docs"},
		{[]string{"packages/db/migrations/0042_add_index.sql"}, "migration"},
		{[]string{"db/migrate/20261201_add_users.rb", "packages/db/migrations/README.md"}, "migration"},
		{[]string{".github/workflows/test.yml", "infra/main.tf"}, "infra"},
		{[]string{"api/Dockerfile", "docker-compose.prod.yml"}, "infra"},
		{[]string{"docs/Dockerfile"}, "infra"},
		{[]string{"docs/db/migrate/README.md"}, "migration"},
		{[]string{"docs/guide.rst"}, "docs"},
		{[]string{"docs/adr/0007-queue.md", "src/queue.go"}, ""},
		{[]string{".autoreview/reviews/adr.md"}, ""},
		{[]string{".github/pull_request_template.md"}, ""},
		{[]string{"src/main.go"}, ""},
	}
	for _, c := range cases {
		got, found, err := Pick(set, c.changed)
		if err != nil || found != (c.want != "") || got.Name != c.want {
			t.Errorf("Pick(%q) = %q %v %v, want %q", c.changed, got.Name, found, err, c.want)
		}
	}
}
