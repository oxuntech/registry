// Package catalog holds the lists of published plugins, skills and MCP
// servers and serves them over HTTP.
package catalog

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Plugin is the marketplace entry for one plugin version.
type Plugin struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Summary string `json:"summary"`
	// Surface is how the plugin draws its view: "none", "wasm" or "web".
	Surface string `json:"surface"`
	// Actions is the number of actions the plugin offers to the agent.
	Actions int `json:"actions"`
	// Files is what a client downloads to install the plugin. Empty for a
	// plugin that is listed but not yet published.
	Files []File `json:"files,omitempty"`
}

// File is one downloadable file of a plugin.
type File struct {
	Name string `json:"name"`
	// SHA256 is the hex digest the client checks the download against.
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

var (
	nameRe    = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	versionRe = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
	// A file name is a plain name: no folders, no leading dot. Only small
	// letters and no dot at the end, so that two names are never one file on
	// macOS and Windows.
	fileRe = regexp.MustCompile(`^[a-z0-9_]([a-z0-9._-]*[a-z0-9_-])?$`)
	// Names Windows keeps for devices, whatever follows the dot.
	deviceRe = regexp.MustCompile(`^(con|prn|aux|nul|com[0-9]|lpt[0-9])(\.|$)`)
	sha256Re = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Catalog is a read-only set of plugins, sorted by name.
type Catalog struct {
	plugins []Plugin
	byName  map[string]Plugin
	skills  []Skill
	servers []Server
}

// New validates the plugins and builds a catalog.
func New(plugins []Plugin) (*Catalog, error) {
	c := &Catalog{byName: make(map[string]Plugin, len(plugins))}
	for _, p := range plugins {
		// The files of skills lie under this name.
		if !nameRe.MatchString(p.Name) || p.Name == "skills" {
			return nil, fmt.Errorf("plugin name %q is not valid", p.Name)
		}
		if _, dup := c.byName[p.Name]; dup {
			return nil, fmt.Errorf("plugin %q is listed twice", p.Name)
		}
		switch p.Surface {
		case "none", "wasm", "web":
		default:
			return nil, fmt.Errorf("plugin %q has unknown surface %q", p.Name, p.Surface)
		}
		// Name and version become folder names on disk, so both are checked.
		if !versionRe.MatchString(p.Version) {
			return nil, fmt.Errorf("plugin %q has version %q; it must look like 1.2.3", p.Name, p.Version)
		}
		seen := make(map[string]bool, len(p.Files))
		for _, f := range p.Files {
			if !fileRe.MatchString(f.Name) || deviceRe.MatchString(f.Name) || seen[f.Name] {
				return nil, fmt.Errorf("plugin %q has a bad or repeated file name %q", p.Name, f.Name)
			}
			if !sha256Re.MatchString(f.SHA256) || f.Size <= 0 {
				return nil, fmt.Errorf("plugin %q: file %q needs a sha256 digest and a size", p.Name, f.Name)
			}
			seen[f.Name] = true
		}
		c.byName[p.Name] = p
		c.plugins = append(c.plugins, p)
	}
	sort.Slice(c.plugins, func(i, j int) bool { return c.plugins[i].Name < c.plugins[j].Name })
	return c, nil
}

// Load reads a catalog from a JSON file holding an array of plugins.
func Load(path string) (*Catalog, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var plugins []Plugin
	if err := json.Unmarshal(data, &plugins); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return New(plugins)
}

// Search returns plugins whose name or summary contains the query, ignoring
// case. An empty query returns everything.
func (c *Catalog) Search(query string) []Plugin {
	query = strings.ToLower(strings.TrimSpace(query))
	out := make([]Plugin, 0, len(c.plugins))
	for _, p := range c.plugins {
		if query == "" || strings.Contains(p.Name, query) || strings.Contains(strings.ToLower(p.Summary), query) {
			out = append(out, p)
		}
	}
	return out
}

// Get returns one plugin by exact name.
func (c *Catalog) Get(name string) (Plugin, bool) {
	p, ok := c.byName[name]
	return p, ok
}

// Handler serves the catalog:
//
//	GET /healthz
//	GET /v1/index.json
//	GET /v1/plugins?q=<text>
//	GET /v1/plugins/{name}
//	GET /v1/plugins/{name}/files/{file}
//	GET /v1/skills/{name}/files/{path}
//
// Files are read from packages/<name>/<version>/<file>, those of skills from
// packages/skills/<name>/<version>/<path>. Only files the
// catalog lists are served; with an empty packages folder none are.
func (c *Catalog) Handler(packages string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/plugins/{name}/files/{file}", func(w http.ResponseWriter, r *http.Request) {
		p, ok := c.Get(r.PathValue("name"))
		listed := false
		for _, f := range p.Files {
			listed = listed || f.Name == r.PathValue("file")
		}
		if !ok || !listed || packages == "" {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "file not found"})
			return
		}
		// Every part of the path was checked against a strict pattern when
		// the catalog was built, so it cannot point outside the folder; a
		// link in it could, and is not followed.
		serveFile(w, r, packages, filepath.Join(p.Name, p.Version, r.PathValue("file")))
	})
	mux.HandleFunc("GET /v1/skills/{name}/files/{file...}", func(w http.ResponseWriter, r *http.Request) {
		name := c.skillFile(r.PathValue("name"), r.PathValue("file"))
		if name == "" || packages == "" {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "file not found"})
			return
		}
		serveFile(w, r, packages, name)
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /v1/index.json", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, c.index())
	})
	mux.HandleFunc("GET /v1/plugins", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"plugins": c.Search(r.URL.Query().Get("q"))})
	})
	mux.HandleFunc("GET /v1/plugins/{name}", func(w http.ResponseWriter, r *http.Request) {
		p, ok := c.Get(r.PathValue("name"))
		if !ok {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "plugin not found"})
			return
		}
		writeJSON(w, http.StatusOK, p)
	})
	return mux
}

// Export writes the catalog as plain files, for a host that only serves
// files:
//
//	<dir>/v1/index.json
//	<dir>/v1/plugins/<name>/files/<file>
//	<dir>/v1/skills/<name>/files/<path>
//
// These are the paths the app asks for, so the folder can be published as
// it is. Every listed file is checked against its size and digest first.
func (c *Catalog) Export(packages, dir string) error {
	root := filepath.Join(dir, "v1")
	for _, p := range c.plugins {
		for _, f := range p.Files {
			from := filepath.Join(p.Name, p.Version, f.Name)
			to := filepath.Join(root, "plugins", p.Name, "files", f.Name)
			if err := copyChecked(packages, from, to, f); err != nil {
				return fmt.Errorf("plugin %q: %w", p.Name, err)
			}
		}
	}
	for _, s := range c.skills {
		for _, f := range s.Files {
			to := filepath.Join(root, "skills", s.Name, "files", filepath.FromSlash(f.Name))
			if err := copyChecked(packages, c.skillFile(s.Name, f.Name), to, f); err != nil {
				return fmt.Errorf("skill %q: %w", s.Name, err)
			}
		}
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	index, err := json.MarshalIndent(c.index(), "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(root, "index.json"), append(index, '\n'), 0o644)
}

// open opens a plain file under packages. A link anywhere on the way is
// refused: git keeps links as they are, and one could name any file of the
// machine this runs on.
func open(packages, name string) (*os.File, error) {
	path := packages
	for _, part := range strings.Split(filepath.ToSlash(name), "/") {
		path = filepath.Join(path, part)
		info, err := os.Lstat(path)
		if err != nil {
			return nil, err
		}
		if info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
			return nil, fmt.Errorf("%s is a link", path)
		}
	}
	root, err := os.OpenRoot(packages)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		_ = f.Close()
		return nil, fmt.Errorf("%s is not a file", path)
	}
	return f, nil
}

// copyChecked writes the file only once it is known to be the listed one.
func copyChecked(packages, from, to string, listed File) error {
	in, err := open(packages, from)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	data, err := io.ReadAll(io.LimitReader(in, listed.Size+1))
	if err != nil {
		return err
	}
	digest := sha256.Sum256(data)
	if int64(len(data)) != listed.Size || hex.EncodeToString(digest[:]) != listed.SHA256 {
		return fmt.Errorf("file %q does not match the size and digest the catalog lists", listed.Name)
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	return os.WriteFile(to, data, 0o644)
}

const (
	// fileMinRate is the slowest download, in bytes per second, that a file
	// response waits for: 64 MB, the most a plugin may hold, in about 17 min.
	fileMinRate    = 64 << 10
	fileWriteGrace = 10 * time.Second
)

// serveFile sends one plugin file as it is. http.ServeFile is not used: it
// redirects any path ending in /index.html to its folder.
func serveFile(w http.ResponseWriter, r *http.Request, packages, name string) {
	f, err := open(packages, name)
	if errors.Is(err, fs.ErrNotExist) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "file not found"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "file cannot be read"})
		return
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "file cannot be read"})
		return
	}
	// The server's WriteTimeout is sized for JSON answers; a file gets time
	// by its size, so a slow link is not cut while a stalled one still is.
	deadline := time.Now().Add(fileWriteGrace + time.Duration(info.Size()/fileMinRate)*time.Second)
	_ = http.NewResponseController(w).SetWriteDeadline(deadline)
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// The response is already committed; a failed write means the client left.
	_ = json.NewEncoder(w).Encode(value)
}
