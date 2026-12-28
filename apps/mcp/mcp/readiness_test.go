package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

// failingFS serves a MapFS but fails to read the named documents.
type failingFS struct {
	fstest.MapFS
	fail map[string]bool
}

func (f failingFS) Open(name string) (fs.File, error) {
	if f.fail[name] {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrPermission}
	}
	return f.MapFS.Open(name)
}

func (f failingFS) ReadFile(name string) ([]byte, error) {
	if f.fail[name] {
		return nil, &fs.PathError{Op: "read", Path: name, Err: fs.ErrPermission}
	}
	return f.MapFS.ReadFile(name)
}

func validDocsFS() fstest.MapFS {
	return fstest.MapFS{
		"en/docs/00-index.md":           {Data: []byte("---\ntitle: Home\n---\nWelcome to the Krewire documentation portal.")},
		"id/docs/00-index.md":           {Data: []byte("---\ntitle: Beranda\n---\nSelamat datang di portal dokumentasi Krewire.")},
		"en/docs/01-overview/01-why.md": {Data: []byte("---\ntitle: Why\n---\nKrewire is a Go-first ecosystem for teams.")},
	}
}

func TestIndexReadiness_Scenarios(t *testing.T) {
	cases := []struct {
		name      string
		fsys      fs.FS
		wantErr   bool
		status    IndexReadiness
		ready     bool
		indexed   int
		expected  int
		failed    int
		httpReady int
	}{
		{name: "missing directory", fsys: nil, status: IndexMissing, httpReady: http.StatusServiceUnavailable},
		{name: "empty directory", fsys: fstest.MapFS{"en/docs/.keep": {Data: []byte("")}}, status: IndexEmpty, httpReady: http.StatusServiceUnavailable},
		{
			name:      "unreadable document",
			fsys:      failingFS{MapFS: validDocsFS(), fail: map[string]bool{"en/docs/01-overview/01-why.md": true}},
			wantErr:   true,
			status:    IndexDegraded,
			indexed:   2,
			expected:  3,
			failed:    1,
			httpReady: http.StatusServiceUnavailable,
		},
		{name: "valid index", fsys: validDocsFS(), status: IndexReady, ready: true, indexed: 3, expected: 3, httpReady: http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			idx, err := NewDocIndexer(tc.fsys)
			if idx == nil {
				t.Fatal("NewDocIndexer must never return a nil index")
			}
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			info := idx.Info()
			if info.Status != tc.status || info.Ready != tc.ready {
				t.Fatalf("status = %s ready=%v, want %s ready=%v", info.Status, info.Ready, tc.status, tc.ready)
			}
			if info.DocumentsIndexed != tc.indexed || info.DocumentsExpected != tc.expected || info.DocumentsFailed != tc.failed {
				t.Fatalf("counts = %+v", info)
			}

			srv := NewServer(idx)
			st := srv.Status()
			if !st.Live {
				t.Error("liveness must be true while the process serves requests")
			}
			if st.Ready != tc.ready {
				t.Errorf("Status().Ready = %v, want %v", st.Ready, tc.ready)
			}
			if !tc.ready && st.Status != "degraded" {
				t.Errorf("a non-ready index must report degraded, got %q", st.Status)
			}

			// No request handler or probe may panic.
			for _, call := range []string{
				`{"name":"search_docs","arguments":{"query":"krewire"}}`,
				`{"name":"get_doc","arguments":{"path":"index"}}`,
				`{"name":"list_docs","arguments":{}}`,
			} {
				srv.HandleRequest(context.Background(), Request{JSONRPC: "2.0", ID: 1, Method: "tools/call", Params: json.RawMessage(call)})
			}
			srv.HandleRequest(context.Background(), Request{JSONRPC: "2.0", ID: 2, Method: "resources/read", Params: json.RawMessage(`{"uri":"krewire://docs/toc"}`)})

			mux := http.NewServeMux()
			NewHTTPTransport(srv).Mount(mux, "/mcp")
			for path, want := range map[string]int{"/mcp/health": http.StatusOK, "/mcp/ready": tc.httpReady} {
				rec := httptest.NewRecorder()
				mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
				if rec.Code != want {
					t.Errorf("GET %s = %d, want %d", path, rec.Code, want)
				}
				var body ServerStatus
				if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
					t.Fatalf("decode %s: %v", path, err)
				}
				if body.Docs.DocumentsIndexed != tc.indexed {
					t.Errorf("%s docs_indexed = %d, want %d", path, body.Docs.DocumentsIndexed, tc.indexed)
				}
			}
		})
	}
}

func TestIndexReadiness_ErrorIsWrapped(t *testing.T) {
	_, err := NewDocIndexer(failingFS{MapFS: validDocsFS(), fail: map[string]bool{"en/docs/00-index.md": true}})
	if !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("expected wrapped fs.ErrPermission, got %v", err)
	}
}

func TestNilIndexer_NoPanic(t *testing.T) {
	var idx *DocIndexer
	if idx.Status() != IndexMissing || idx.Ready() || idx.Count() != 0 {
		t.Fatal("nil index must report missing")
	}
	_ = idx.Info()
	_ = idx.Search("x", "en", 5)
	_ = idx.List("en")
	if _, err := idx.Get("x", "en"); err == nil {
		t.Fatal("Get on nil index must fail")
	}
	srv := NewServer(nil)
	if srv.Status().Ready {
		t.Fatal("server with nil index must not be ready")
	}
}
