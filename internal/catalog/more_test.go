package catalog

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var ours = Origin{Publisher: "oxuntech", Source: "https://github.com/oxuntech/registry"}

func skill(files ...string) Skill {
	s := Skill{Name: "notes", Version: "1.0.0", Summary: "Writes notes", Origin: ours}
	for _, name := range files {
		digest := sha256.Sum256([]byte(name))
		s.Files = append(s.Files, File{Name: name, SHA256: hex.EncodeToString(digest[:]), Size: int64(len(name))})
	}
	return s
}

func server(config Config) Server {
	return Server{Name: "tracker", Version: "2.1.0", Summary: "Issues", Origin: ours, Config: config}
}

func TestSkillsWithUnsafeFilesAreRefused(t *testing.T) {
	if err := skill("SKILL.md", "references/Style.md").check(); err != nil {
		t.Fatal(err)
	}
	for _, files := range [][]string{
		{},
		{"readme.md"},
		{"SKILL.md", "skill.md"},
		{"SKILL.md", "../x"},
		{"SKILL.md", "a//b"},
		{"SKILL.md", "/etc/x"},
		{"SKILL.md", `a\b`},
		{"SKILL.md", ".git/hooks"},
		{"SKILL.md", "a/NUL.md"},
		{"SKILL.md", "a/b/c/d/e.md"},
	} {
		if err := skill(files...).check(); err == nil {
			t.Errorf("%q was taken", files)
		}
	}
	other := skill("SKILL.md")
	other.Source = "https://github.com/someone/registry"
	if other.check() == nil {
		t.Error("a source of somebody else was taken")
	}
}

func TestServersMustBePinnedAndHoldNoKeys(t *testing.T) {
	for _, config := range []Config{
		{Command: "npx", Args: []string{"-y", "@oxuntech/x@2.1.0"}, Env: map[string]string{"X_TOKEN": "${X_TOKEN}"}},
		{Command: "uvx", Args: []string{"x==2.1.0"}},
		{Command: "docker", Args: []string{"run", "-i", "x@sha256:" + strings.Repeat("a", 64)}},
		{URL: "https://mcp.example.com/v1"},
	} {
		if err := server(config).check(); err != nil {
			t.Errorf("%v: %v", config, err)
		}
	}
	for _, config := range []Config{
		{},
		{Command: "npx", Args: []string{"-y", "@oxuntech/x"}},
		{Command: "npx", Args: []string{"-y", "@oxuntech/x@latest"}},
		{Command: "/bin/sh", Args: []string{"x@1.2.3"}},
		{Command: "npx", Args: []string{"x@1.2.3"}, Env: map[string]string{"API_KEY": "sk-1"}},
		{URL: "http://mcp.example.com"},
		{URL: "https://user@mcp.example.com"},
		{Command: "npx", Args: []string{"x@1.2.3"}, URL: "https://a.example"},
	} {
		if server(config).check() == nil {
			t.Errorf("%v was taken", config)
		}
	}
}

func TestSkillsAreServedAndExported(t *testing.T) {
	packages := t.TempDir()
	s := skill("SKILL.md", "references/style.md")
	for _, f := range s.Files {
		path := filepath.Join(packages, "skills", s.Name, s.Version, filepath.FromSlash(f.Name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(f.Name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	c, err := New(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.AddMore([]Skill{s}, []Server{server(Config{URL: "https://a.example"})}); err != nil {
		t.Fatal(err)
	}

	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c.Handler(packages).ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}
	if w := get("/v1/skills/notes/files/references/style.md"); w.Code != 200 || w.Body.String() != "references/style.md" {
		t.Errorf("got %d %q", w.Code, w.Body)
	}
	if w := get("/v1/skills/notes/files/other.md"); w.Code != 404 {
		t.Errorf("a file that is not listed: %d", w.Code)
	}
	var index Index
	if err := json.Unmarshal(get("/v1/index.json").Body.Bytes(), &index); err != nil {
		t.Fatal(err)
	}
	if index.Plugins == nil || len(index.Skills) != 1 || len(index.Servers) != 1 {
		t.Errorf("index: %+v", index)
	}

	site := t.TempDir()
	if err := c.Export(packages, site); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(site, "v1/skills/notes/files/references/style.md"))
	if err != nil || string(data) != "references/style.md" {
		t.Errorf("exported %q, %v", data, err)
	}
	c.skills[0].Files[0].SHA256 = strings.Repeat("0", 64)
	if c.Export(packages, t.TempDir()) == nil {
		t.Error("a file that is not the listed one was exported")
	}
}

func TestTheCatalogOfThisRepositoryIsGood(t *testing.T) {
	c, err := Load("../../data/plugins.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.LoadMore("../../data"); err != nil {
		t.Fatal(err)
	}
	if err := c.Export("../../data/packages", t.TempDir()); err != nil {
		t.Fatal(err)
	}
}
