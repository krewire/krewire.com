package mcp

import (
	"encoding/json"
	"strings"
	"testing"
	"testing/fstest"
	"unicode/utf8"
)

func rankingFixture(t *testing.T) *DocIndexer {
	t.Helper()
	fsys := fstest.MapFS{
		"en/docs/01-orm.md": {Data: []byte("---\ntitle: Database ORM\ndescription: Query builder and schema migrations\ntags:\n  - database\n---\nUse migrations to evolve the schema. Postgres and SQLite drivers are supported.")},
		"en/docs/02-cache.md": {Data: []byte("---\ntitle: Cache\ndescription: Memory and Redis cache drivers\n---\nCache values with a TTL. " +
			strings.Repeat("database database database ", 50))},
		"en/docs/03-zero.md":     {Data: []byte("---\ntitle: Configuration\ndescription: Conventions instead of files\n---\nKrewire is zero config by default: no configuration file is needed.")},
		"en/docs/04-zero-ish.md": {Data: []byte("---\ntitle: Settings\ndescription: Overrides\n---\nThere is zero tolerance for a config drift; settings live in env.")},
		"id/docs/01-orm.md":      {Data: []byte("---\ntitle: ORM Basis Data\ndescription: Pembangun kueri dan migrasi skema\n---\nGunakan migrasi untuk mengubah skema basis data.")},
		"id/docs/02-cache.md":    {Data: []byte("---\ntitle: Cache\ndescription: Driver cache memori dan Redis\n---\nSimpan nilai dengan TTL kedaluwarsa.")},
	}
	idx, err := NewDocIndexer(fsys)
	if err != nil {
		t.Fatal(err)
	}
	return idx
}

func top(results []SearchResult) string {
	if len(results) == 0 {
		return ""
	}
	return results[0].CleanPath
}

func TestSearchRanking_Regressions(t *testing.T) {
	idx := rankingFixture(t)
	cases := []struct {
		name, query, locale, wantTop string
		wantCount                    int // -1: any
	}{
		{"exact title word", "cache", "en", "cache", -1},
		{"partial term prefix", "migrat", "en", "orm", -1},
		{"multi-term", "postgres migrations", "en", "orm", -1},
		{"repetition does not dominate", "database", "en", "orm", -1},
		{"exact phrase filters", `"zero config"`, "en", "zero", 1},
		{"phrase plus term", `"zero config" krewire`, "en", "zero", 1},
		{"punctuation ignored", "cache!!! (ttl)?", "en", "cache", -1},
		{"indonesian", "migrasi skema", "id", "orm", -1},
		{"indonesian stopwords", "cara menggunakan cache", "id", "cache", -1},
		{"locale isolation", "pembangun", "en", "", 0},
		{"no result", "qwxzv", "en", "", 0},
		{"only stopwords", "the and of", "en", "", 0},
		{"missing phrase", `"no such phrase"`, "en", "", 0},
	}
	for _, tc := range cases {
		res := idx.Search(tc.query, tc.locale, 5)
		if got := top(res); got != tc.wantTop {
			t.Errorf("%s: %q top = %q, want %q", tc.name, tc.query, got, tc.wantTop)
		}
		if tc.wantCount >= 0 && len(res) != tc.wantCount {
			t.Errorf("%s: %q returned %d results, want %d", tc.name, tc.query, len(res), tc.wantCount)
		}
		if res == nil {
			t.Errorf("%s: results must be an empty slice, not nil", tc.name)
		}
	}
	// Ties are broken deterministically by path.
	a, b := idx.Search("cache", "all", 5), idx.Search("cache", "all", 5)
	for i := range a {
		if a[i].Path != b[i].Path || a[i].Locale != b[i].Locale {
			t.Fatal("ranking is not deterministic")
		}
	}
}

func TestSearchExcerpt_BoundedAndUTF8Safe(t *testing.T) {
	long := strings.Repeat("Ekosistem Krewire — 日本語 テキスト ", 40) + " target-term appears here " + strings.Repeat("ä ", 300)
	fsys := fstest.MapFS{"en/docs/01-x.md": {Data: []byte("---\ntitle: X\n---\n" + long)}}
	idx, _ := NewDocIndexer(fsys)
	for _, limit := range []int{40, 120, MaxExcerptRunes} {
		idx.SetExcerptLimit(limit)
		res := idx.Search("target", "en", 1)
		if len(res) != 1 {
			t.Fatal("expected a match")
		}
		ex := res[0].Excerpt
		if n := utf8.RuneCountInString(ex); n > limit {
			t.Errorf("limit %d: excerpt has %d runes", limit, n)
		}
		if !utf8.ValidString(ex) {
			t.Errorf("limit %d: excerpt is not valid UTF-8", limit)
		}
		if !strings.Contains(ex, "target") {
			t.Errorf("limit %d: excerpt %q is not centered on the match", limit, ex)
		}
	}
}

func TestSearchResponse_StaysWithinBudget(t *testing.T) {
	idx := loadContentIndex(t)
	srv := NewServer(idx)
	for _, q := range []string{"krewire", "component", "go", "komponen", "security cloud agent workload"} {
		for _, locale := range []string{"en", "id", "all"} {
			res, _ := callToolRPC(t, srv, "search_docs", `{"query":"`+q+`","locale":"`+locale+`","limit":20}`)
			if res["isError"] != false {
				t.Fatalf("%q: %v", q, res)
			}
			b, _ := json.Marshal(res["structuredContent"])
			budget := SearchEnvelopeBudgetBytes + 20*SearchResultBudgetBytes
			if len(b) > budget {
				t.Errorf("%q/%s: structured response %d bytes exceeds budget %d", q, locale, len(b), budget)
			}
			for _, r := range res["structuredContent"].(map[string]any)["results"].([]any) {
				rb, _ := json.Marshal(r)
				if len(rb) > SearchResultBudgetBytes {
					t.Errorf("%q: one result is %d bytes (budget %d)", q, len(rb), SearchResultBudgetBytes)
				}
				if _, has := r.(map[string]any)["content"]; has {
					t.Fatal("search results must not carry document bodies")
				}
			}
		}
	}
}

func TestSearchThenGet_ReturnsFullContent(t *testing.T) {
	idx := loadContentIndex(t)
	for _, locale := range []string{"en", "id"} {
		for _, r := range idx.Search("mcp", locale, 5) {
			page, err := idx.Get(r.CleanPath, locale)
			if err != nil || page.Content == "" || page.Path != r.Path {
				t.Errorf("get_doc(%s, %s) after search: %v", r.CleanPath, locale, err)
			}
			if len(page.Content) <= len(r.Excerpt) {
				t.Errorf("%s: full content is not larger than the excerpt", r.CleanPath)
			}
		}
	}
}
