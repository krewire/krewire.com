package mcp

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"net/url"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// IndexReadiness represents the operational readiness status of the documentation indexer.
type IndexReadiness string

const (
	// IndexReady means at least one document was indexed and no document failed.
	IndexReady IndexReadiness = "ready"
	// IndexEmpty means the content source was readable but held no Markdown documents.
	IndexEmpty IndexReadiness = "empty"
	// IndexDegraded means some documents (or the walk itself) failed; the index is partial.
	IndexDegraded IndexReadiness = "degraded"
	// IndexMissing means no content source was configured or discovered.
	IndexMissing IndexReadiness = "missing"
)

// IndexInfo is the readiness and provenance record of a documentation index.
// It never contains filesystem paths, so it is safe to expose on public health endpoints.
type IndexInfo struct {
	Status            IndexReadiness `json:"status"`
	Ready             bool           `json:"ready"`
	DocumentsExpected int            `json:"documents_expected"`
	DocumentsIndexed  int            `json:"documents_indexed"`
	DocumentsFailed   int            `json:"documents_failed"`
	Locales           map[string]int `json:"locales"`
	IndexedAt         string         `json:"indexed_at"`
	ContentDigest     string         `json:"content_digest,omitempty"`
}

// Search bounds. They are part of the search_docs contract.
const (
	DefaultSearchLimit = 5
	MaxSearchLimit     = 20
	MaxExcerptRunes    = 200
	MaxQueryRunes      = 256
)

// DocPage represents a fully parsed documentation chapter.
type DocPage struct {
	Path        string   `json:"path"`       // e.g. "02-getting-started/01-quickstart"
	CleanPath   string   `json:"clean_path"` // e.g. "getting-started/quickstart"
	Locale      string   `json:"locale"`     // "en" or "id"
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Tags        []string `json:"tags,omitempty"`
	Content     string   `json:"content"`
	URL         string   `json:"url"` // e.g. "https://krewire.com/docs/getting-started/quickstart"
}

// DocSummary represents documentation chapter metadata without the full markdown body.
type DocSummary struct {
	Path        string   `json:"path"`
	CleanPath   string   `json:"clean_path"`
	Locale      string   `json:"locale"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Tags        []string `json:"tags,omitempty"`
	URL         string   `json:"url"`
}

// SearchResult contains a search match with scoring and bounded excerpt (never the full document body).
type SearchResult struct {
	Path        string   `json:"path"`
	CleanPath   string   `json:"clean_path"`
	Locale      string   `json:"locale"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Tags        []string `json:"tags,omitempty"`
	URL         string   `json:"url"`
	Score       int      `json:"score"`
	Excerpt     string   `json:"excerpt"`
}

// DocIndexer provides in-memory indexing and lexical search over Krewire documentation.
type DocIndexer struct {
	mu        sync.RWMutex
	pages     []DocPage
	status    IndexReadiness
	err       error
	expected  int
	failed    int
	digest    string
	indexedAt time.Time
}

// NewDocIndexer parses and indexes markdown documents from the provided filesystem.
//
// It always returns a non-nil *DocIndexer. A nil filesystem yields an index in the
// IndexMissing state. Documents that cannot be read are skipped and counted, the index
// is marked IndexDegraded, and a non-nil error describing the first failure is returned
// so callers can apply a fail-fast policy.
func NewDocIndexer(contentFS fs.FS) (*DocIndexer, error) {
	idx := &DocIndexer{
		status:    IndexMissing,
		indexedAt: time.Now().UTC(),
	}
	if contentFS == nil {
		return idx, nil
	}

	h := sha256.New()
	var firstErr error
	walkErr := fs.WalkDir(contentFS, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			idx.failed++
			if firstErr == nil {
				firstErr = err
			}
			if d != nil && d.IsDir() && path != "." {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() || !strings.HasSuffix(path, ".md") {
			return nil
		}
		idx.expected++

		data, err := fs.ReadFile(contentFS, path)
		if err != nil {
			idx.failed++
			if firstErr == nil {
				firstErr = err
			}
			return nil
		}
		h.Write([]byte(path))
		h.Write([]byte{0})
		h.Write(data)

		idx.pages = append(idx.pages, parseDocPage(path, string(data)))
		return nil
	})
	if walkErr != nil && firstErr == nil {
		firstErr = walkErr
		idx.failed++
	}
	idx.digest = "sha256:" + hex.EncodeToString(h.Sum(nil))[:16]

	switch {
	case firstErr != nil:
		idx.status = IndexDegraded
		idx.err = firstErr
		return idx, fmt.Errorf("indexing docs: %d of %d documents failed: %w", idx.failed, idx.expected, firstErr)
	case len(idx.pages) > 0:
		idx.status = IndexReady
	default:
		idx.status = IndexEmpty
	}
	return idx, nil
}

// Status returns the current operational readiness of the indexer.
func (idx *DocIndexer) Status() IndexReadiness {
	if idx == nil {
		return IndexMissing
	}
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return idx.status
}

// Ready reports whether the index is fully usable (IndexReady).
func (idx *DocIndexer) Ready() bool { return idx.Status() == IndexReady }

// Info returns the readiness and provenance record of the index.
func (idx *DocIndexer) Info() IndexInfo {
	if idx == nil {
		return IndexInfo{Status: IndexMissing, Locales: map[string]int{}}
	}
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	locales := map[string]int{}
	for _, p := range idx.pages {
		locales[p.Locale]++
	}
	return IndexInfo{
		Status:            idx.status,
		Ready:             idx.status == IndexReady,
		DocumentsExpected: idx.expected,
		DocumentsIndexed:  len(idx.pages),
		DocumentsFailed:   idx.failed,
		Locales:           locales,
		IndexedAt:         idx.indexedAt.Format(time.RFC3339),
		ContentDigest:     idx.digest,
	}
}

// Error returns the underlying indexing error if degraded.
func (idx *DocIndexer) Error() error {
	if idx == nil {
		return fmt.Errorf("indexer is nil")
	}
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return idx.err
}

// Count returns the total number of indexed documentation pages.
func (idx *DocIndexer) Count() int {
	if idx == nil {
		return 0
	}
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return len(idx.pages)
}

// Search finds documentation pages matching the given query string.
// Results are token-bounded: only metadata and a bounded excerpt are returned, never full markdown content.
func (idx *DocIndexer) Search(query string, locale string, limit int) []SearchResult {
	if idx == nil {
		return nil
	}
	idx.mu.RLock()
	defer idx.mu.RUnlock()

	if limit <= 0 {
		limit = 5
	}
	if locale == "" {
		locale = "en"
	} else {
		locale = strings.ToLower(strings.TrimSpace(locale))
	}

	rawQuery := strings.TrimSpace(query)
	tokens := strings.Fields(strings.ToLower(rawQuery))
	if len(tokens) == 0 {
		return nil
	}

	var results []SearchResult
	queryLower := strings.ToLower(rawQuery)

	for _, page := range idx.pages {
		if page.Locale != locale && locale != "all" {
			continue
		}

		score := 0
		titleLower := strings.ToLower(page.Title)
		descLower := strings.ToLower(page.Description)
		pathLower := strings.ToLower(page.Path)
		contentLower := strings.ToLower(page.Content)

		// Exact phrase match boosts
		if strings.Contains(titleLower, queryLower) {
			score += 100
		} else if strings.Contains(descLower, queryLower) {
			score += 50
		} else if strings.Contains(contentLower, queryLower) {
			score += 30
		}

		for _, token := range tokens {
			if strings.Contains(titleLower, token) {
				score += 25
			}
			if strings.Contains(descLower, token) {
				score += 15
			}
			if strings.Contains(pathLower, token) {
				score += 10
			}
			for _, tag := range page.Tags {
				if strings.Contains(strings.ToLower(tag), token) {
					score += 20
				}
			}
			// Frequency damped body match (max 3 occurrences counted)
			count := strings.Count(contentLower, token)
			if count > 3 {
				count = 3
			}
			score += count * 4
		}

		if score > 0 {
			excerpt := generateBoundedExcerpt(page.Content, tokens, 200)
			results = append(results, SearchResult{
				Path:        page.Path,
				CleanPath:   page.CleanPath,
				Locale:      page.Locale,
				Title:       page.Title,
				Description: page.Description,
				Tags:        page.Tags,
				URL:         page.URL,
				Score:       score,
				Excerpt:     excerpt,
			})
		}
	}

	sort.Slice(results, func(i, j int) bool {
		return results[i].Score > results[j].Score
	})

	if len(results) > limit {
		results = results[:limit]
	}

	return results
}

// Get retrieves a single documentation page by path and locale, returning full content.
func (idx *DocIndexer) Get(rawPath string, locale string) (*DocPage, error) {
	if idx == nil {
		return nil, fmt.Errorf("documentation indexer is not available")
	}
	idx.mu.RLock()
	defer idx.mu.RUnlock()

	rawPath = strings.TrimSpace(rawPath)
	if rawPath == "" {
		return nil, fmt.Errorf("path argument is required. Use list_docs to view available paths")
	}

	normPath, detectedLocale := normalizeDocInputPath(rawPath)
	if locale == "" {
		if detectedLocale != "" {
			locale = detectedLocale
		} else {
			locale = "en"
		}
	} else {
		locale = strings.ToLower(strings.TrimSpace(locale))
	}

	cleanTarget := stripNumericPrefixes(normPath)

	// Phase 1: Exact matches by Path or CleanPath
	for _, page := range idx.pages {
		if page.Locale != locale && locale != "all" {
			continue
		}
		if page.Path == normPath ||
			page.CleanPath == normPath ||
			page.Path == cleanTarget ||
			page.CleanPath == cleanTarget {
			return &page, nil
		}
	}

	// Phase 2: Root index aliases
	if normPath == "index" || normPath == "00-index" || normPath == "" {
		for _, page := range idx.pages {
			if page.Locale != locale && locale != "all" {
				continue
			}
			if page.Path == "00-index" || page.CleanPath == "index" {
				return &page, nil
			}
		}
	}

	// Phase 3: Directory index aliases
	for _, page := range idx.pages {
		if page.Locale != locale && locale != "all" {
			continue
		}
		if page.Path == normPath+"/00-index" ||
			page.Path == normPath+"/index" ||
			page.Path == cleanTarget+"/00-index" ||
			(cleanTarget != "" && page.CleanPath == cleanTarget) {
			return &page, nil
		}
	}

	// Phase 4: Suffix segment matches
	if normPath != "" {
		for _, page := range idx.pages {
			if page.Locale != locale && locale != "all" {
				continue
			}
			if strings.HasSuffix(page.Path, "/"+normPath) ||
				(cleanTarget != "" && cleanTarget != "index" && strings.HasSuffix(page.CleanPath, "/"+cleanTarget)) {
				return &page, nil
			}
		}
	}

	return nil, fmt.Errorf("documentation page not found: %q (locale: %q). Available paths can be discovered using list_docs", rawPath, locale)
}

// List returns documentation chapter metadata (without markdown bodies) for a given locale.
func (idx *DocIndexer) List(locale string) []DocSummary {
	if idx == nil {
		return nil
	}
	idx.mu.RLock()
	defer idx.mu.RUnlock()

	if locale == "" {
		locale = "en"
	} else {
		locale = strings.ToLower(strings.TrimSpace(locale))
	}

	var out []DocSummary
	for _, page := range idx.pages {
		if page.Locale == locale || locale == "all" {
			out = append(out, DocSummary{
				Path:        page.Path,
				CleanPath:   page.CleanPath,
				Locale:      page.Locale,
				Title:       page.Title,
				Description: page.Description,
				Tags:        page.Tags,
				URL:         page.URL,
			})
		}
	}

	sort.Slice(out, func(i, j int) bool {
		return out[i].Path < out[j].Path
	})

	return out
}

func parseDocPage(fullPath, raw string) DocPage {
	rel := filepath.ToSlash(fullPath)
	rel = strings.TrimPrefix(rel, "content/")
	rel = strings.TrimSuffix(rel, ".md")

	parts := strings.Split(rel, "/")
	locale := "en"
	if len(parts) > 0 && (parts[0] == "en" || parts[0] == "id") {
		locale = parts[0]
		parts = parts[1:]
	}
	if len(parts) > 0 && parts[0] == "docs" {
		parts = parts[1:]
	}

	subPath := strings.Join(parts, "/")
	cleanPath := stripNumericPrefixes(subPath)

	title := cleanTitleFromPath(parts)
	desc := ""
	var tags []string

	body := raw
	if strings.HasPrefix(raw, "---") {
		parts := strings.SplitN(raw, "---", 3)
		if len(parts) >= 3 {
			fm := parts[1]
			body = strings.TrimSpace(parts[2])

			scanner := bufio.NewScanner(strings.NewReader(fm))
			inTags := false
			for scanner.Scan() {
				line := strings.TrimSpace(scanner.Text())
				if strings.HasPrefix(line, "title:") {
					title = cleanYAMLString(strings.TrimPrefix(line, "title:"))
					inTags = false
				} else if strings.HasPrefix(line, "description:") {
					desc = cleanYAMLString(strings.TrimPrefix(line, "description:"))
					inTags = false
				} else if strings.HasPrefix(line, "tags:") {
					inTags = true
				} else if inTags && strings.HasPrefix(line, "- ") {
					tags = append(tags, strings.TrimPrefix(line, "- "))
				} else if inTags && !strings.HasPrefix(line, "-") && strings.Contains(line, ":") {
					inTags = false
				}
			}
		}
	}

	if desc == "" {
		desc = fallbackDescription(body)
	}

	canonicalURL := "https://krewire.com/docs"
	if cleanPath != "" && cleanPath != "index" {
		canonicalURL = "https://krewire.com/docs/" + cleanPath
	}
	if locale == "id" {
		canonicalURL = "https://krewire.com/id/docs"
		if cleanPath != "" && cleanPath != "index" {
			canonicalURL = "https://krewire.com/id/docs/" + cleanPath
		}
	}

	return DocPage{
		Path:        subPath,
		CleanPath:   cleanPath,
		Locale:      locale,
		Title:       title,
		Description: desc,
		Tags:        tags,
		Content:     body,
		URL:         canonicalURL,
	}
}

func stripNumericPrefixes(p string) string {
	parts := strings.Split(p, "/")
	var cleaned []string
	for _, part := range parts {
		if idx := strings.Index(part, "-"); idx != -1 {
			prefix := part[:idx]
			allDigits := len(prefix) > 0
			for _, r := range prefix {
				if r < '0' || r > '9' {
					allDigits = false
					break
				}
			}
			if allDigits {
				part = part[idx+1:]
			}
		}
		cleaned = append(cleaned, part)
	}
	return strings.Join(cleaned, "/")
}

func cleanTitleFromPath(parts []string) string {
	if len(parts) == 0 {
		return "Documentation"
	}
	last := parts[len(parts)-1]
	if idx := strings.Index(last, "-"); idx != -1 {
		last = last[idx+1:]
	}
	words := strings.Split(last, "-")
	for i, w := range words {
		if len(w) > 0 {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(words, " ")
}

func cleanYAMLString(s string) string {
	s = strings.TrimSpace(s)
	s = strings.Trim(s, `"'`)
	return s
}

func normalizeDocInputPath(p string) (normPath string, detectedLocale string) {
	p = strings.TrimSpace(p)

	if strings.Contains(p, "://") {
		if u, err := url.Parse(p); err == nil {
			p = u.Path
		}
	}

	if idx := strings.IndexAny(p, "?#"); idx != -1 {
		p = p[:idx]
	}

	p = filepath.ToSlash(p)
	p = strings.Trim(p, "/")

	p = strings.TrimPrefix(p, "usr/share/nginx/html/")
	p = strings.TrimPrefix(p, "content/")

	if strings.HasPrefix(p, "id/docs/") {
		detectedLocale = "id"
		p = strings.TrimPrefix(p, "id/docs/")
	} else if strings.HasPrefix(p, "en/docs/") {
		detectedLocale = "en"
		p = strings.TrimPrefix(p, "en/docs/")
	} else if strings.HasPrefix(p, "id/") {
		detectedLocale = "id"
		p = strings.TrimPrefix(p, "id/")
	} else if strings.HasPrefix(p, "en/") {
		detectedLocale = "en"
		p = strings.TrimPrefix(p, "en/")
	}

	p = strings.TrimPrefix(p, "docs/")
	p = strings.Trim(p, "/")
	p = strings.TrimSuffix(p, ".md")
	p = strings.TrimSuffix(p, ".html")

	return p, detectedLocale
}

func fallbackDescription(body string) string {
	lines := strings.Split(body, "\n")
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if len(l) > 20 && !strings.HasPrefix(l, "#") && !strings.HasPrefix(l, "---") && !strings.HasPrefix(l, "```") {
			runes := []rune(l)
			if len(runes) > 160 {
				return string(runes[:157]) + "..."
			}
			return l
		}
	}
	return "Documentation manuscript"
}

// generateBoundedExcerpt generates a rune-safe, context-bounded excerpt around matched tokens.
func generateBoundedExcerpt(content string, tokens []string, maxRunes int) string {
	if maxRunes <= 0 {
		maxRunes = 200
	}

	lines := strings.Split(content, "\n")
	var candidate string

	for _, line := range lines {
		clean := strings.TrimSpace(line)
		if len(clean) < 20 || strings.HasPrefix(clean, "#") || strings.HasPrefix(clean, "---") || strings.HasPrefix(clean, "```") {
			continue
		}
		cleanLower := strings.ToLower(clean)
		for _, token := range tokens {
			if strings.Contains(cleanLower, token) {
				candidate = clean
				break
			}
		}
		if candidate != "" {
			break
		}
	}

	if candidate == "" {
		for _, line := range lines {
			clean := strings.TrimSpace(line)
			if len(clean) >= 20 && !strings.HasPrefix(clean, "#") && !strings.HasPrefix(clean, "---") && !strings.HasPrefix(clean, "```") {
				candidate = clean
				break
			}
		}
	}

	if candidate == "" {
		candidate = content
	}

	// Safe rune-aware truncation
	runes := []rune(candidate)
	if len(runes) <= maxRunes {
		return candidate
	}

	truncated := string(runes[:maxRunes-3])
	// Try to truncate at word boundary
	if lastSpace := strings.LastIndex(truncated, " "); lastSpace > maxRunes/2 {
		truncated = truncated[:lastSpace]
	}

	if !utf8.ValidString(truncated) {
		truncated = strings.ToValidUTF8(truncated, "")
	}

	return truncated + "..."
}
