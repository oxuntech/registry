package catalog

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func sample(t *testing.T) *Catalog {
	t.Helper()
	c, err := New([]Plugin{
		{Name: "git-review", Version: "0.1.0", Summary: "Read diffs and pull requests as compact hunks", Surface: "none", Actions: 6},
		{Name: "canvas", Version: "0.1.0", Summary: "Vector canvas: select, restyle and export shapes", Surface: "wasm", Actions: 4},
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// The catalog that is published must load, and its files must be the ones
// it lists.
func TestPublishedData(t *testing.T) {
	c, err := Load("../../data/plugins.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Export("../../data/packages", t.TempDir()); err != nil {
		t.Fatal(err)
	}
}

func get(t *testing.T, c *Catalog, method, path string) (int, map[string]any) {
	t.Helper()
	rec := httptest.NewRecorder()
	c.Handler("").ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	body := map[string]any{}
	if rec.Body.Len() > 0 && rec.Header().Get("Content-Type") == "application/json" {
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s %s: body is not JSON: %v", method, path, err)
		}
	}
	return rec.Code, body
}

func TestSearch(t *testing.T) {
	c := sample(t)
	if got := c.Search(""); len(got) != 2 || got[0].Name != "canvas" {
		t.Fatalf("empty query: %+v", got)
	}
	if got := c.Search("  DIFFS "); len(got) != 1 || got[0].Name != "git-review" {
		t.Fatalf("summary match, case and spaces ignored: %+v", got)
	}
	if got := c.Search("nothing"); got == nil || len(got) != 0 {
		t.Fatalf("no match must be an empty list, got %#v", got)
	}
}

func TestHandler(t *testing.T) {
	c := sample(t)

	if code, body := get(t, c, "GET", "/healthz"); code != 200 || body["status"] != "ok" {
		t.Fatalf("healthz: %d %v", code, body)
	}

	code, body := get(t, c, "GET", "/v1/plugins?q=canvas")
	plugins, _ := body["plugins"].([]any)
	if code != 200 || len(plugins) != 1 {
		t.Fatalf("list: %d %v", code, body)
	}

	code, body = get(t, c, "GET", "/v1/plugins?q=nothing")
	if plugins, ok := body["plugins"].([]any); code != 200 || !ok || len(plugins) != 0 {
		t.Fatalf("no match must be an empty JSON array: %d %v", code, body)
	}

	if code, body := get(t, c, "GET", "/v1/plugins/git-review"); code != 200 || body["actions"] != float64(6) {
		t.Fatalf("get: %d %v", code, body)
	}
	code, body = get(t, c, "GET", "/v1/index.json")
	if plugins, _ := body["plugins"].([]any); code != 200 || len(plugins) != 2 {
		t.Fatalf("index: %d %v", code, body)
	}
	if code, body := get(t, c, "GET", "/v1/plugins/missing"); code != 404 || body["error"] == nil {
		t.Fatalf("missing: %d %v", code, body)
	}
	if code, _ := get(t, c, "POST", "/v1/plugins"); code != http.StatusMethodNotAllowed {
		t.Fatalf("POST must be rejected, got %d", code)
	}
}

func TestNewRejectsBadData(t *testing.T) {
	ok := Plugin{Name: "a", Version: "0.1.0", Summary: "s", Surface: "none"}
	digest := hex.EncodeToString(make([]byte, sha256.Size))
	cases := map[string][]Plugin{
		"bad name":    {{Name: "Bad Name", Surface: "none"}},
		"duplicate":   {ok, ok},
		"bad surface": {{Name: "a", Version: "0.1.0", Surface: "native"}},
		"bad version": {{Name: "a", Version: "../1", Surface: "none"}},
		"file in a folder": {{Name: "a", Version: "0.1.0", Surface: "none",
			Files: []File{{Name: "../x", SHA256: digest, Size: 1}}}},
		"hidden file": {{Name: "a", Version: "0.1.0", Surface: "none",
			Files: []File{{Name: ".env", SHA256: digest, Size: 1}}}},
		"file without digest": {{Name: "a", Version: "0.1.0", Surface: "none",
			Files: []File{{Name: "x", SHA256: "abc", Size: 1}}}},
		"file listed twice": {{Name: "a", Version: "0.1.0", Surface: "none",
			Files: []File{{Name: "x", SHA256: digest, Size: 1}, {Name: "x", SHA256: digest, Size: 1}}}},
	}
	for name, plugins := range cases {
		if _, err := New(plugins); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	if _, err := Load("no-such-file.json"); err == nil {
		t.Error("missing file: expected an error")
	}
}

func TestFiles(t *testing.T) {
	packages := t.TempDir()
	content := []byte("plugin bytes")
	sum := sha256.Sum256(content)
	dir := filepath.Join(packages, "demo", "1.0.0")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// One file the catalog lists, and one it does not.
	for _, name := range []string{"demo.wasm", "secret.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	c, err := New([]Plugin{{
		Name: "demo", Version: "1.0.0", Summary: "s", Surface: "wasm",
		Files: []File{{Name: "demo.wasm", SHA256: hex.EncodeToString(sum[:]), Size: int64(len(content))}},
	}})
	if err != nil {
		t.Fatal(err)
	}

	fetch := func(packages, path string) (int, string) {
		rec := httptest.NewRecorder()
		c.Handler(packages).ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		return rec.Code, rec.Body.String()
	}

	if code, body := fetch(packages, "/v1/plugins/demo/files/demo.wasm"); code != 200 || body != string(content) {
		t.Fatalf("listed file: %d %q", code, body)
	}
	for _, path := range []string{
		"/v1/plugins/demo/files/secret.txt",
		"/v1/plugins/demo/files/missing.wasm",
		"/v1/plugins/other/files/demo.wasm",
	} {
		if code, _ := fetch(packages, path); code != 404 {
			t.Errorf("%s: got %d, want 404", path, code)
		}
	}
	if code, _ := fetch("", "/v1/plugins/demo/files/demo.wasm"); code != 404 {
		t.Errorf("without a packages folder nothing is served, got %d", code)
	}
}

// A web plugin ships index.html; it must be served as is, not redirected to
// its folder.
func TestFilesIndexHTML(t *testing.T) {
	packages := t.TempDir()
	content := []byte("<!doctype html><title>notes</title>")
	sum := sha256.Sum256(content)
	dir := filepath.Join(packages, "notes", "0.1.0")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.html"), content, 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := New([]Plugin{{
		Name: "notes", Version: "0.1.0", Summary: "s", Surface: "web",
		Files: []File{{Name: "index.html", SHA256: hex.EncodeToString(sum[:]), Size: int64(len(content))}},
	}})
	if err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	c.Handler(packages).ServeHTTP(rec, httptest.NewRequest("GET", "/v1/plugins/notes/files/index.html", nil))
	if rec.Code != 200 || rec.Body.String() != string(content) {
		t.Fatalf("index.html: %d %q, Location %q", rec.Code, rec.Body.String(), rec.Header().Get("Location"))
	}
	if got := rec.Header().Get("Content-Type"); got != "application/octet-stream" {
		t.Errorf("Content-Type: %q", got)
	}
}

func TestExport(t *testing.T) {
	packages := t.TempDir()
	content := []byte("plugin bytes")
	sum := sha256.Sum256(content)
	dir := filepath.Join(packages, "demo", "1.0.0")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "demo.wasm"), content, 0o644); err != nil {
		t.Fatal(err)
	}
	listed := File{Name: "demo.wasm", SHA256: hex.EncodeToString(sum[:]), Size: int64(len(content))}
	c, err := New([]Plugin{{Name: "demo", Version: "1.0.0", Summary: "s", Surface: "wasm", Files: []File{listed}}})
	if err != nil {
		t.Fatal(err)
	}

	out := t.TempDir()
	if err := c.Export(packages, out); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(out, "v1", "plugins", "demo", "files", "demo.wasm"))
	if err != nil || string(got) != string(content) {
		t.Fatalf("exported file: %q, %v", got, err)
	}
	index, err := os.ReadFile(filepath.Join(out, "v1", "index.json"))
	if err != nil {
		t.Fatal(err)
	}
	var answer struct {
		Plugins []Plugin `json:"plugins"`
	}
	if err := json.Unmarshal(index, &answer); err != nil || len(answer.Plugins) != 1 || answer.Plugins[0].Files[0] != listed {
		t.Fatalf("index: %s, %v", index, err)
	}

	// A file that no longer matches the catalog is not published.
	if err := os.WriteFile(filepath.Join(dir, "demo.wasm"), []byte("other bytes!"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := c.Export(packages, t.TempDir()); err == nil {
		t.Error("changed file: expected an error")
	}
}

// The server's WriteTimeout is sized for JSON answers. A file can take much
// longer to download on a slow link, and that must not cut it.
func TestFilesOutlastWriteTimeout(t *testing.T) {
	packages := t.TempDir()
	content := make([]byte, 8<<20)
	for i := range content {
		content[i] = byte(i)
	}
	sum := sha256.Sum256(content)
	dir := filepath.Join(packages, "big", "1.0.0")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "big.wasm"), content, 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := New([]Plugin{{
		Name: "big", Version: "1.0.0", Summary: "s", Surface: "wasm",
		Files: []File{{Name: "big.wasm", SHA256: hex.EncodeToString(sum[:]), Size: int64(len(content))}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(c.Handler(packages))
	srv.Config.ReadTimeout = 200 * time.Millisecond
	srv.Config.WriteTimeout = 200 * time.Millisecond
	srv.Start()
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/v1/plugins/big/files/big.wasm")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	// About 64 KiB every 10 ms: the download takes well over a second.
	var got []byte
	chunk := make([]byte, 64<<10)
	for {
		n, err := resp.Body.Read(chunk)
		got = append(got, chunk[:n]...)
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("after %d of %d bytes: %v", len(got), len(content), err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !bytes.Equal(got, content) {
		t.Fatalf("got %d bytes, want %d", len(got), len(content))
	}
}
