package mcp

import (
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

// Search is lexical: there are no embeddings or semantic models. Each query
// term is matched against tokenized title, tags, path, description, and body;
// field matches are weighted, body frequency saturates (so repetition cannot
// dominate), rare terms weigh more (BM25-style IDF), exact words beat
// prefixes, and results that cover more query terms rank higher. "Quoted
// phrases" must appear verbatim (case-insensitive) in the page.
const (
	weightTitle = 5.0
	weightTags  = 4.0
	weightPath  = 3.0
	weightDesc  = 2.5
	weightBody  = 1.5
	prefixMatch = 0.7
	// MaxResultDescriptionRunes bounds the description echoed in search results.
	MaxResultDescriptionRunes = 300
	// MaxResultTags bounds the tags echoed in search results.
	MaxResultTags = 10
	// SearchResultBudgetBytes is the documented upper bound of one serialized
	// search result; a search_docs response stays within
	// SearchEnvelopeBudgetBytes + limit*SearchResultBudgetBytes.
	SearchResultBudgetBytes   = 1536
	SearchEnvelopeBudgetBytes = 512
)

// SearchResult contains a search match with scoring and bounded excerpt (never the full document body).
type SearchResult struct {
	Path        string   `json:"path"`
	CleanPath   string   `json:"clean_path"`
	Locale      string   `json:"locale"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Tags        []string `json:"tags,omitempty"`
	URL         string   `json:"url"`
	Score       int      `json:"score"` // relative relevance within one response; not comparable across queries
	Excerpt     string   `json:"excerpt"`
}

var stopwords = map[string]bool{
	// English
	"the": true, "an": true, "and": true, "or": true, "of": true, "to": true, "in": true, "on": true,
	"for": true, "with": true, "is": true, "are": true, "how": true, "what": true, "do": true, "does": true,
	"can": true, "my": true, "use": true, "using": true, "by": true, "it": true, "be": true, "from": true,
	// Indonesian
	"di": true, "dan": true, "yang": true, "untuk": true, "dengan": true, "ke": true, "dari": true,
	"ini": true, "itu": true, "cara": true, "apa": true, "bagaimana": true, "atau": true, "pada": true,
	"menggunakan": true, "dalam": true,
}

// tokenize lowercases s and splits it on any rune that is not a letter or digit.
func tokenize(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

func queryTerms(s string) []string {
	seen := map[string]bool{}
	var out []string
	for _, t := range tokenize(s) {
		if stopwords[t] || seen[t] || (len([]rune(t)) < 2 && !unicode.IsDigit([]rune(t)[0])) {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	return out
}

var phraseRe = regexp.MustCompile(`"([^"]+)"`)

// parseQuery splits a query into required quoted phrases and scored terms.
func parseQuery(q string) (phrases, terms []string) {
	for _, m := range phraseRe.FindAllStringSubmatch(q, -1) {
		if toks := tokenize(m[1]); len(toks) > 0 {
			phrases = append(phrases, strings.Join(toks, " "))
		}
	}
	return phrases, queryTerms(strings.ReplaceAll(q, `"`, " "))
}

func normalizeSpace(s string) string { return strings.Join(strings.Fields(s), " ") }

// pageTerms is the precomputed lexical index of one page.
type pageTerms struct {
	title, tags, path, desc map[string]bool
	body                    map[string]int
	all                     map[string]bool
	text                    string // " "-joined tokens of title, description, and body, padded, for phrase matching
	titleText               string // " "-joined title tokens, padded
}

func termSet(s string) map[string]bool {
	m := map[string]bool{}
	for _, t := range tokenize(s) {
		m[t] = true
	}
	return m
}

func analyzePage(p DocPage) pageTerms {
	pt := pageTerms{
		title:     termSet(p.Title),
		tags:      termSet(strings.Join(p.Tags, " ")),
		path:      termSet(p.CleanPath),
		desc:      termSet(p.Description),
		body:      map[string]int{},
		all:       map[string]bool{},
		text:      " " + strings.Join(tokenize(p.Title+"\n"+p.Description+"\n"+p.Content), " ") + " ",
		titleText: " " + strings.Join(tokenize(p.Title), " ") + " ",
	}
	for _, t := range tokenize(p.Content) {
		pt.body[t]++
	}
	for _, m := range []map[string]bool{pt.title, pt.tags, pt.path, pt.desc} {
		for t := range m {
			pt.all[t] = true
		}
	}
	for t := range pt.body {
		pt.all[t] = true
	}
	return pt
}

// setMatch returns 1 for an exact word, prefixMatch for a word starting with
// term (terms of 3+ runes), or 0.
func setMatch(set map[string]bool, term string) float64 {
	if set[term] {
		return 1
	}
	if len([]rune(term)) < 3 {
		return 0
	}
	for w := range set {
		if strings.HasPrefix(w, term) {
			return prefixMatch
		}
	}
	return 0
}

func bodyFreq(body map[string]int, term string) float64 {
	tf := float64(body[term])
	if len([]rune(term)) >= 3 {
		for w, n := range body {
			if w != term && strings.HasPrefix(w, term) {
				tf += prefixMatch * float64(n)
			}
		}
	}
	return tf
}

// SetExcerptLimit sets the maximum excerpt length in runes (default MaxExcerptRunes).
func (idx *DocIndexer) SetExcerptLimit(runes int) {
	if idx == nil || runes < 20 {
		return
	}
	idx.mu.Lock()
	idx.excerpt = runes
	idx.mu.Unlock()
}

// Search ranks documentation pages of a locale ("all" for every locale)
// against query. Results contain metadata and a bounded excerpt only.
func (idx *DocIndexer) Search(query string, locale string, limit int) []SearchResult {
	if idx == nil {
		return nil
	}
	idx.mu.RLock()
	defer idx.mu.RUnlock()

	if limit <= 0 {
		limit = DefaultSearchLimit
	}
	locale = strings.ToLower(strings.TrimSpace(locale))
	if locale == "" {
		locale = "en"
	}
	phrases, terms := parseQuery(query)
	if len(terms) == 0 && len(phrases) == 0 {
		return []SearchResult{}
	}
	fullQuery := " " + strings.Join(tokenize(query), " ") + " "

	var candidates []int
	for i, p := range idx.pages {
		if locale == "all" || p.Locale == locale {
			candidates = append(candidates, i)
		}
	}
	n := float64(len(candidates))
	idf := map[string]float64{}
	for _, t := range terms {
		df := 0.0
		for _, i := range candidates {
			if setMatch(idx.terms[i].all, t) > 0 {
				df++
			}
		}
		idf[t] = math.Log(1 + (n-df+0.5)/(df+0.5))
	}

	type scored struct {
		i     int
		score float64
	}
	var hits []scored
	for _, i := range candidates {
		pt := idx.terms[i]
		ok := true
		for _, ph := range phrases {
			if !strings.Contains(pt.text, " "+ph+" ") {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		score, matched := 0.0, 0
		for _, t := range terms {
			field := math.Max(math.Max(weightTitle*setMatch(pt.title, t), weightTags*setMatch(pt.tags, t)),
				math.Max(weightPath*setMatch(pt.path, t), weightDesc*setMatch(pt.desc, t)))
			tf := bodyFreq(pt.body, t)
			body := weightBody * tf / (tf + 1.2)
			if field+body > 0 {
				matched++
				score += idf[t] * (field + body)
			}
		}
		if len(terms) > 0 {
			if matched == 0 {
				continue
			}
			score *= 0.5 + 0.5*float64(matched)/float64(len(terms))
		}
		if len(terms) > 1 && strings.Contains(pt.titleText, fullQuery) {
			score += 4
		}
		for _, ph := range phrases {
			score += 3
			if strings.Contains(pt.titleText, " "+ph+" ") {
				score += 4
			}
		}
		hits = append(hits, scored{i, score})
	}

	sort.SliceStable(hits, func(a, b int) bool {
		if hits[a].score != hits[b].score {
			return hits[a].score > hits[b].score
		}
		return idx.pages[hits[a].i].Path < idx.pages[hits[b].i].Path
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}

	results := make([]SearchResult, 0, len(hits))
	for _, h := range hits {
		p := idx.pages[h.i]
		tags := p.Tags
		if len(tags) > MaxResultTags {
			tags = tags[:MaxResultTags]
		}
		results = append(results, SearchResult{
			Path:        p.Path,
			CleanPath:   p.CleanPath,
			Locale:      p.Locale,
			Title:       p.Title,
			Description: truncateRunes(p.Description, MaxResultDescriptionRunes),
			Tags:        tags,
			URL:         p.URL,
			Score:       int(math.Round(h.score * 100)),
			Excerpt:     generateBoundedExcerpt(p.Content, phrases, terms, idx.excerpt),
		})
	}
	return results
}

// truncateRunes shortens s to at most max runes, cutting at a word boundary
// when one is close and marking the cut with an ellipsis.
func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	cut := string(r[:max-1])
	if i := strings.LastIndex(cut, " "); i > len(cut)/2 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,.;:") + "…"
}

var mdNoise = strings.NewReplacer("**", "", "__", "", "`", "")
var mdLink = regexp.MustCompile(`\[([^\]]+)\]\([^)]*\)`)
var inlineHTML = regexp.MustCompile(`</?(?:code|strong|em|b|i|span|a|kbd)(?:\s[^>]*)?>`)

// generateBoundedExcerpt returns at most maxRunes runes of the most relevant
// prose line, centered on the first match. It never returns the whole body.
func generateBoundedExcerpt(content string, phrases, terms []string, maxRunes int) string {
	if maxRunes <= 0 {
		maxRunes = MaxExcerptRunes
	}
	var best string
	bestHits, inFence := -1, false
	for _, line := range strings.Split(content, "\n") {
		clean := strings.TrimSpace(line)
		if strings.HasPrefix(clean, "```") {
			inFence = !inFence
			continue
		}
		if inFence || len(clean) < 20 || strings.HasPrefix(clean, "#") || strings.HasPrefix(clean, "|") || strings.HasPrefix(clean, "---") || strings.HasPrefix(clean, "<") {
			continue
		}
		clean = mdLink.ReplaceAllString(mdNoise.Replace(strings.TrimLeft(clean, "-*> ")), "$1")
		clean = inlineHTML.ReplaceAllString(clean, "")
		lineText := " " + strings.Join(tokenize(clean), " ") + " "
		hits := 0
		for _, ph := range phrases {
			if strings.Contains(lineText, " "+ph+" ") {
				hits += 3
			}
		}
		words := termSet(clean)
		for _, t := range terms {
			if setMatch(words, t) > 0 {
				hits++
			}
		}
		if hits > bestHits {
			best, bestHits = clean, hits
		}
	}
	if best == "" {
		return truncateRunes(normalizeSpace(content), maxRunes)
	}
	r := []rune(best)
	if len(r) <= maxRunes {
		return best
	}
	// Center the window on the first matching term when it lies beyond the cut.
	lower := []rune(strings.ToLower(best))
	start := 0
	for _, t := range append(append([]string{}, phrases...), terms...) {
		if i := strings.Index(string(lower), t); i >= 0 {
			pos := len([]rune(string(lower)[:i]))
			if pos > maxRunes/2 {
				start = pos - maxRunes/4
			}
			break
		}
	}
	if start > 0 {
		if start+maxRunes-2 > len(r) {
			start = len(r) - (maxRunes - 2)
		}
		return "…" + truncateRunes(strings.TrimLeft(string(r[start:]), " "), maxRunes-1)
	}
	return truncateRunes(best, maxRunes)
}
