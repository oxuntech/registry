package catalog

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func listed(name, body string) File {
	digest := sha256.Sum256([]byte(body))
	return File{Name: name, SHA256: hex.EncodeToString(digest[:]), Size: int64(len(body))}
}

func one(t *testing.T, files ...File) (*Catalog, error) {
	t.Helper()
	return New([]Plugin{{Name: "demo", Version: "1.0.0", Surface: "none", Files: files}})
}

// Names that are one file on macOS or Windows must not both be listed.
func TestFileNamesAreTheSameEverywhere(t *testing.T) {
	for _, bad := range []string{"Plugin.TOML", "plugin.toml.", "nul", "con.toml", "com1.wasm", "../x", ".env"} {
		if _, err := one(t, listed(bad, "x")); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
	for _, good := range []string{"plugin.toml", "index.html", "a", "console.js"} {
		if _, err := one(t, listed(good, "x")); err != nil {
			t.Errorf("%q: %v", good, err)
		}
	}
}

func TestLinksAreNotFollowed(t *testing.T) {
	base := t.TempDir()
	packages := filepath.Join(base, "packages")
	folder := filepath.Join(packages, "demo", "1.0.0")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(base, "secret")
	inside := filepath.Join(folder, "real.txt")
	for _, path := range []string{outside, inside} {
		if err := os.WriteFile(path, []byte("secret"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, target := range map[string]string{"out.txt": outside, "in.txt": "real.txt"} {
		if err := os.Symlink(target, filepath.Join(folder, name)); err != nil {
			t.Skip("no links here:", err)
		}
		c, err := one(t, listed(name, "secret"))
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		c.Handler(packages).ServeHTTP(rec, httptest.NewRequest("GET", "/v1/plugins/demo/files/"+name, nil))
		if rec.Code == 200 {
			t.Errorf("%s was served", name)
		}
		if err := c.Export(packages, t.TempDir()); err == nil {
			t.Errorf("%s was exported", name)
		}
	}
}

func TestExportWritesNothingThatDoesNotMatch(t *testing.T) {
	packages, site := t.TempDir(), t.TempDir()
	folder := filepath.Join(packages, "demo", "1.0.0")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "a.txt"), []byte("other"), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := one(t, listed("a.txt", "right"))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Export(packages, site); err == nil {
		t.Fatal("a file that does not match was exported")
	}
	if _, err := os.Stat(filepath.Join(site, "v1/plugins/demo/files/a.txt")); err == nil {
		t.Fatal("it was left in the site")
	}
}
