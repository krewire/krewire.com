package mcp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

type relevanceCase struct {
	Kind     string   `json:"kind"`
	Locale   string   `json:"locale"`
	Query    string   `json:"query"`
	Relevant []string `json:"relevant"`
}

// loadContentIndex indexes the real documentation tree: $KREWIRE_CONTENT_DIR
// (content/ of krewire/krewire, set by scripts/sh/mcp-gates.sh) or, for older
// checkouts, ../../content.
func loadContentIndex(t *testing.T) *DocIndexer {
	t.Helper()
	dir := os.Getenv("KREWIRE_CONTENT_DIR")
	if dir == "" {
		dir = filepath.Join("..", "..", "content")
	}
	if _, err := os.Stat(dir); err != nil {
		t.Skipf("content tree not available at %s: %v", dir, err)
	}
	idx, err := NewDocIndexer(os.DirFS(dir))
	if err != nil || !idx.Ready() {
		t.Fatalf("indexing content: %v (%s)", err, idx.Status())
	}
	return idx
}

// TestRelevanceBenchmark reports Recall@5 and MRR over the fixed EN/ID query
// set in testdata/relevance.json and guards against ranking regressions.
func TestRelevanceBenchmark(t *testing.T) {
	idx := loadContentIndex(t)
	b, err := os.ReadFile("testdata/relevance.json")
	if err != nil {
		t.Fatal(err)
	}
	var corpus struct {
		Version int             `json:"version"`
		Queries []relevanceCase `json:"queries"`
	}
	if err := json.Unmarshal(b, &corpus); err != nil {
		t.Fatal(err)
	}

	type agg struct{ n, recall, rr float64 }
	byKind := map[string]*agg{}
	var total agg
	for _, q := range corpus.Queries {
		results := idx.Search(q.Query, q.Locale, 5)
		if len(q.Relevant) == 0 {
			if len(results) != 0 {
				t.Errorf("%q: expected no results, got %d (top %s)", q.Query, len(results), results[0].CleanPath)
			}
			continue
		}
		want := map[string]bool{}
		for _, r := range q.Relevant {
			want[r] = true
		}
		rank := 0
		for i, r := range results {
			if want[r.CleanPath] && r.Locale == q.Locale {
				rank = i + 1
				break
			}
		}
		a := byKind[q.Kind]
		if a == nil {
			a = &agg{}
			byKind[q.Kind] = a
		}
		for _, x := range []*agg{a, &total} {
			x.n++
			if rank > 0 {
				x.recall++
				x.rr += 1 / float64(rank)
			}
		}
		if rank == 0 {
			got := []string{}
			for _, r := range results {
				got = append(got, r.CleanPath)
			}
			t.Logf("miss %-6s %q -> %v", q.Kind, q.Query, got)
		}
	}
	for kind, a := range byKind {
		t.Logf("%-8s n=%2.0f Recall@5=%.2f MRR=%.2f", kind, a.n, a.recall/a.n, a.rr/a.n)
	}
	recall, mrr := total.recall/total.n, total.rr/total.n
	t.Logf("corpus v%d: n=%.0f Recall@5=%.3f MRR=%.3f", corpus.Version, total.n, recall, mrr)
	if recall < 0.9 || mrr < 0.75 {
		t.Fatalf("relevance regression: Recall@5=%.3f (min 0.90) MRR=%.3f (min 0.75)", recall, mrr)
	}
}
