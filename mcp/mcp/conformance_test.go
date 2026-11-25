package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func TestComponents_66CatalogParity(t *testing.T) {
	cat := NewComponentCatalog()
	count := cat.Count()
	if count != 66 {
		t.Fatalf("expected 66 components in authoritative catalog, got %d", count)
	}

	allComps := cat.List("")
	if len(allComps) != 66 {
		t.Fatalf("expected List(\"\") to return 66 components, got %d", len(allComps))
	}

	// Verify key components exist
	for _, name := range []string{"Button", "Card", "Badge", "Alert", "Input", "Modal", "Table", "Tabs", "Navbar", "Footer"} {
		comp, err := cat.Get(name)
		if err != nil {
			t.Fatalf("failed to get component %q: %v", name, err)
		}
		if comp.Name != name {
			t.Errorf("expected component name %q, got %q", name, comp.Name)
		}
		if comp.Category == "" {
			t.Errorf("expected non-empty category for %q", name)
		}
		if comp.Description == "" {
			t.Errorf("expected non-empty description for %q", name)
		}
		if comp.Template == "" {
			t.Errorf("expected template source populated for %q", name)
		}
	}

	// Test category filtering
	cats := cat.Categories()
	if len(cats) == 0 {
		t.Fatal("expected non-empty categories")
	}
	for _, c := range cats {
		filtered := cat.List(c)
		if len(filtered) == 0 {
			t.Errorf("category %q returned 0 components", c)
		}
		for _, comp := range filtered {
			if !strings.EqualFold(comp.Category, c) {
				t.Errorf("component %q has category %q, want %q", comp.Name, comp.Category, c)
			}
		}
	}

	// Non-existent component
	_, err := cat.Get("NonExistentComponent123")
	if err == nil {
		t.Fatal("expected error for non-existent component")
	}
}

func TestEcosystem_ManifestProvenance(t *testing.T) {
	manifest := GetEcosystemManifest()
	if manifest.ManifestVersion == "" {
		t.Error("expected non-empty ManifestVersion")
	}
	if manifest.LastVerified == "" {
		t.Error("expected non-empty LastVerified")
	}
	if len(manifest.Repositories) != 12 {
		t.Fatalf("expected 12 ecosystem repositories, got %d", len(manifest.Repositories))
	}

	repoMap := make(map[string]RepoInfo)
	for _, r := range manifest.Repositories {
		repoMap[r.Name] = r
		if r.CanonicalURL == "" {
			t.Errorf("repo %q missing CanonicalURL", r.Name)
		}
		if r.Status != "active" {
			t.Errorf("repo %q has unexpected status %q", r.Name, r.Status)
		}
	}

	// Verify all 12 canonical repositories
	expectedRepos := []string{
		"agent", "krewire", "hub", "krew", "tui", "ui", "cloud", "auth", "dash", "internal", "krewire.com", "krewire.github.io",
	}
	for _, name := range expectedRepos {
		if _, ok := repoMap[name]; !ok {
			t.Errorf("missing expected repository %q in ecosystem manifest", name)
		}
	}

	// Verify rules
	rules := GetArchitectureRules()
	if len(rules) < 6 {
		t.Errorf("expected at least 6 architectural rules, got %d", len(rules))
	}
}

func TestSearchDocs_TokenBounded(t *testing.T) {
	mockFS := fstest.MapFS{
		"content/en/docs/01-overview/01-why.md": &fstest.MapFile{
			Data: []byte(`---
title: "Why Krewire"
description: "Philosophy and motivation behind the ecosystem"
tags:
  - philosophy
  - foundation
---
# Why Krewire
Krewire is an end-to-end digital SDLC ecosystem in pure Go. It provides seamless fullstack engineering with zero CGO dependencies.
This document has many lines of detailed explanations and tutorials that should not be transferred during a simple search operation.
`),
		},
	}

	idx, err := NewDocIndexer(mockFS)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	results := idx.Search("SDLC", "en", 5)
	if len(results) == 0 {
		t.Fatal("expected search match for 'SDLC'")
	}

	r := results[0]
	if r.Title != "Why Krewire" {
		t.Errorf("expected title 'Why Krewire', got %q", r.Title)
	}
	if r.Excerpt == "" {
		t.Error("expected non-empty excerpt")
	}
	if len([]rune(r.Excerpt)) > 205 {
		t.Errorf("excerpt too long (%d runes), expected <= 200", len([]rune(r.Excerpt)))
	}

	// Verify JSON serialization contains no "content" field
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatalf("failed to marshal SearchResult: %v", err)
	}
	var rawMap map[string]any
	if err := json.Unmarshal(b, &rawMap); err != nil {
		t.Fatalf("failed to unmarshal: %v", err)
	}
	if _, hasContent := rawMap["content"]; hasContent {
		t.Error("SearchResult must NOT contain 'content' field in ordinary search results")
	}
}

func TestTools_TypedStructuredOutputs(t *testing.T) {
	srv := NewServer(createTestIndexer())
	ctx := context.Background()

	// 1. search_docs returns structuredContent
	searchReq := Request{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "tools/call",
		Params:  json.RawMessage(`{"name":"search_docs","arguments":{"query":"quickstart"}}`),
	}
	resp := srv.HandleRequest(ctx, searchReq)
	if resp == nil || resp.Error != nil {
		t.Fatalf("unexpected error response: %+v", resp)
	}
	resMap := resp.Result.(map[string]any)
	if resMap["isError"] != false {
		t.Error("expected isError to be false")
	}
	if resMap["structuredContent"] == nil {
		t.Fatal("expected structuredContent to be populated")
	}

	// 2. list_components returns structuredContent with 66 components
	compReq := Request{
		JSONRPC: "2.0",
		ID:      2,
		Method:  "tools/call",
		Params:  json.RawMessage(`{"name":"list_components","arguments":{}}`),
	}
	resp2 := srv.HandleRequest(ctx, compReq)
	resMap2 := resp2.Result.(map[string]any)
	if resMap2["structuredContent"] == nil {
		t.Fatal("expected structuredContent for list_components")
	}

	// 3. get_ecosystem returns structuredContent
	ecoReq := Request{
		JSONRPC: "2.0",
		ID:      3,
		Method:  "tools/call",
		Params:  json.RawMessage(`{"name":"get_ecosystem","arguments":{}}`),
	}
	resp3 := srv.HandleRequest(ctx, ecoReq)
	resMap3 := resp3.Result.(map[string]any)
	if resMap3["structuredContent"] == nil {
		t.Fatal("expected structuredContent for get_ecosystem")
	}

	// 4. check_layering_rule returns structuredContent
	ruleReq := Request{
		JSONRPC: "2.0",
		ID:      4,
		Method:  "tools/call",
		Params:  json.RawMessage(`{"name":"check_layering_rule","arguments":{"from":"krew","to":"pkg/model"}}`),
	}
	resp4 := srv.HandleRequest(ctx, ruleReq)
	resMap4 := resp4.Result.(map[string]any)
	if resMap4["structuredContent"] == nil {
		t.Fatal("expected structuredContent for check_layering_rule")
	}

	// 5. Error case: missing argument returns isError: true and structured error
	badReq := Request{
		JSONRPC: "2.0",
		ID:      5,
		Method:  "tools/call",
		Params:  json.RawMessage(`{"name":"get_component","arguments":{}}`),
	}
	resp5 := srv.HandleRequest(ctx, badReq)
	resMap5 := resp5.Result.(map[string]any)
	if resMap5["isError"] != true {
		t.Fatal("expected isError: true for missing component name")
	}
	structuredErr, ok := resMap5["structuredContent"].(map[string]any)
	if !ok || structuredErr["error"] == nil {
		t.Fatal("expected structured error in structuredContent")
	}
}

func TestIndexReadiness_SafeFallback(t *testing.T) {
	// Nil filesystem returns non-nil empty indexer
	idx, err := NewDocIndexer(nil)
	if err != nil {
		t.Fatalf("unexpected error for nil FS: %v", err)
	}
	if idx == nil {
		t.Fatal("expected non-nil indexer")
	}
	if idx.Status() != IndexEmpty {
		t.Errorf("expected IndexEmpty, got %s", idx.Status())
	}
	if idx.Count() != 0 {
		t.Errorf("expected count 0, got %d", idx.Count())
	}

	// Server initialized with empty indexer does not panic
	srv := NewServer(idx)
	st := srv.Status()
	if st.DocsStatus != "empty" {
		t.Errorf("expected docs_status 'empty', got %s", st.DocsStatus)
	}
	if st.Status != "ready" { // empty is ready in fallback mode
		t.Errorf("expected status 'ready', got %s", st.Status)
	}

	// Server handles docs search without panic
	res := idx.Search("anything", "en", 5)
	if len(res) != 0 {
		t.Errorf("expected 0 results, got %d", len(res))
	}

	// Server handles get without panic
	_, err = idx.Get("anything", "en")
	if err == nil {
		t.Fatal("expected error on get from empty index")
	}
}

func TestHTTPTransport_MethodRestrictions(t *testing.T) {
	srv := NewServer(createTestIndexer())
	h := NewHTTPTransport(srv)
	mux := http.NewServeMux()
	h.Mount(mux, "/mcp")

	// 1. /sse with POST must return 405
	reqSSE := httptest.NewRequest(http.MethodPost, "/mcp/sse", nil)
	wSSE := httptest.NewRecorder()
	mux.ServeHTTP(wSSE, reqSSE)
	if wSSE.Code != http.StatusMethodNotAllowed {
		t.Errorf("expected 405 on POST /mcp/sse, got %d", wSSE.Code)
	}

	// 2. /message with GET must return 405
	reqMsg := httptest.NewRequest(http.MethodGet, "/mcp/message", nil)
	wMsg := httptest.NewRecorder()
	mux.ServeHTTP(wMsg, reqMsg)
	if wMsg.Code != http.StatusMethodNotAllowed {
		t.Errorf("expected 405 on GET /mcp/message, got %d", wMsg.Code)
	}

	// 3. /health with POST must return 405
	reqHealth := httptest.NewRequest(http.MethodPost, "/mcp/health", nil)
	wHealth := httptest.NewRecorder()
	mux.ServeHTTP(wHealth, reqHealth)
	if wHealth.Code != http.StatusMethodNotAllowed {
		t.Errorf("expected 405 on POST /mcp/health, got %d", wHealth.Code)
	}
}

func TestHTTPTransport_MaxBytes413(t *testing.T) {
	srv := NewServer(createTestIndexer())
	h := NewHTTPTransport(srv)
	mux := http.NewServeMux()
	h.Mount(mux, "/mcp")

	// Payload > 1 MB
	oversized := strings.Repeat("A", (1<<20)+100)
	req := httptest.NewRequest(http.MethodPost, "/mcp/message", strings.NewReader(oversized))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	mux.ServeHTTP(w, req)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("expected 413 on payload > 1MB, got %d", w.Code)
	}
}

func TestHTTPTransport_BackpressureNoDrop(t *testing.T) {
	srv := NewServer(createTestIndexer())
	h := NewHTTPTransport(srv)
	h.sessionBuffer = 1 // small buffer for testing

	sessionID := "test-session-backpressure"
	ch, err := h.registerSession(sessionID)
	if err != nil {
		t.Fatalf("failed to register session: %v", err)
	}
	defer h.unregisterSession(sessionID)

	// Fill channel to saturation
	ch <- &Response{JSONRPC: "2.0", ID: 999}

	// Next message must not be silently accepted with 202
	mux := http.NewServeMux()
	h.Mount(mux, "/mcp")

	reqBody := `{"jsonrpc":"2.0","id":1,"method":"ping"}`
	req := httptest.NewRequest(http.MethodPost, "/mcp/message?sessionId="+sessionID, strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")

	// Create context with short timeout to simulate fast queue rejection
	ctx, cancel := context.WithTimeout(req.Context(), 50*time.Millisecond)
	defer cancel()
	req = req.WithContext(ctx)

	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	// Must be rejected (either 429 or 408), NEVER 202
	if w.Code == http.StatusAccepted {
		t.Fatalf("CRITICAL: Message was silently dropped while server returned HTTP 202 Accepted!")
	}
}

func TestHTTPTransport_ConcurrentSessionLimit(t *testing.T) {
	srv := NewServer(createTestIndexer())
	h := NewHTTPTransport(srv)
	h.maxConcurrentSessions = 2 // small limit for testing

	_, _ = h.registerSession("session-1")
	_, _ = h.registerSession("session-2")

	// 3rd session should be rejected with 503
	_, err := h.registerSession("session-3")
	if err == nil {
		t.Fatal("expected error when max concurrent sessions exceeded")
	}
}
