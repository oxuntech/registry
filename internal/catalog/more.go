package catalog

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Origin says whose an entry is and where its source can be read.
type Origin struct {
	// Publisher is the owner of the source on its host: a GitHub user or
	// organisation.
	Publisher string `json:"publisher"`
	// Source is the https address where a person can read it.
	Source string `json:"source"`
}

// Skill is a folder with a SKILL.md that a model reads.
type Skill struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Summary string `json:"summary"`
	Origin
	// Files are named by their path in the folder, SKILL.md among them.
	Files []File `json:"files"`
}

// Server is an MCP server: how to start or reach it. The registry holds
// none of its files.
type Server struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Summary string `json:"summary"`
	Origin
	Config Config `json:"config"`
}

// Config is an entry of `mcpServers` as MCP clients read it. A value of the
// person stands in it as ${NAME}.
type Config struct {
	Command string            `json:"command,omitempty"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	URL     string            `json:"url,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

const (
	maxSkillFiles = 60
	maxSkillBytes = 5 << 20
	maxDepth      = 4
)

var (
	// A name as the skill format allows it.
	skillRe = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	partRe  = regexp.MustCompile(`^[A-Za-z0-9_]([A-Za-z0-9._-]*[A-Za-z0-9_-])?$`)
	ownerRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}$`)
	// A package with the exact version after it, as npx and uvx take it.
	pinnedRe = regexp.MustCompile(`(@|==|:)v?[0-9]+(\.[0-9]+)+[0-9A-Za-z.+-]*$|@sha256:[0-9a-f]{64}$`)
	secretRe = regexp.MustCompile(`(?i)key|token|secret|pass|auth|credential`)
)

func (o Origin) check() error {
	if !ownerRe.MatchString(o.Publisher) {
		return fmt.Errorf("publisher %q is not the name of an owner", o.Publisher)
	}
	u, err := url.Parse(o.Source)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return fmt.Errorf("source %q must be an https address", o.Source)
	}
	if u.Host == "github.com" {
		owner, _, _ := strings.Cut(strings.TrimPrefix(u.Path, "/"), "/")
		if !strings.EqualFold(owner, o.Publisher) {
			return fmt.Errorf("source %q does not belong to %q", o.Source, o.Publisher)
		}
	}
	return nil
}

func checkText(name, version, summary string) error {
	if len(name) > 64 || !skillRe.MatchString(name) {
		return fmt.Errorf("name %q is not valid", name)
	}
	if !versionRe.MatchString(version) {
		return fmt.Errorf("version %q must look like 1.2.3", version)
	}
	if n := len([]rune(summary)); n == 0 || n > 1024 {
		return errors.New("the summary must have 1 to 1024 characters")
	}
	return nil
}

func (s Skill) check() error {
	if err := errors.Join(checkText(s.Name, s.Version, s.Summary), s.Origin.check()); err != nil {
		return err
	}
	if len(s.Files) > maxSkillFiles {
		return fmt.Errorf("it has more than %d files", maxSkillFiles)
	}
	seen := make(map[string]bool, len(s.Files))
	var size int64
	for _, f := range s.Files {
		parts := strings.Split(f.Name, "/")
		bad := len(parts) > maxDepth
		for _, part := range parts {
			bad = bad || !partRe.MatchString(part) || deviceRe.MatchString(strings.ToLower(part))
		}
		// Two names may be one file on macOS and Windows.
		small := strings.ToLower(f.Name)
		if bad || seen[small] {
			return fmt.Errorf("bad or repeated file name %q", f.Name)
		}
		seen[small] = true
		if !sha256Re.MatchString(f.SHA256) || f.Size <= 0 || f.Size > maxSkillBytes {
			return fmt.Errorf("file %q needs a sha256 digest and a size", f.Name)
		}
		size += f.Size
	}
	if size > maxSkillBytes {
		return fmt.Errorf("it is larger than %d bytes", maxSkillBytes)
	}
	for _, f := range s.Files {
		if f.Name == "SKILL.md" {
			return nil
		}
	}
	return errors.New("it has no SKILL.md")
}

func (s Server) check() error {
	if err := errors.Join(checkText(s.Name, s.Version, s.Summary), s.Origin.check()); err != nil {
		return err
	}
	c := s.Config
	if (c.Command == "") == (c.URL == "") {
		return errors.New("it needs a command or an address, and not both")
	}
	if c.URL != "" {
		u, err := url.Parse(c.URL)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			return fmt.Errorf("address %q must be https", c.URL)
		}
	} else {
		if !partRe.MatchString(c.Command) {
			return fmt.Errorf("command %q must be the name of a program", c.Command)
		}
		pinned := false
		for _, arg := range c.Args {
			pinned = pinned || pinnedRe.MatchString(arg)
		}
		// What people agree to must be what runs tomorrow.
		if !pinned {
			return errors.New("name the exact version of the package in the arguments, as in pkg@1.2.3")
		}
	}
	for _, values := range []map[string]string{c.Env, c.Headers} {
		for name, value := range values {
			if secretRe.MatchString(name) && !strings.Contains(value, "${") {
				return fmt.Errorf("%s must be ${NAME}: a key does not belong in the catalog", name)
			}
		}
	}
	return nil
}

// AddMore takes the skills and servers into the catalog.
func (c *Catalog) AddMore(skills []Skill, servers []Server) error {
	names := make(map[string]bool)
	for _, s := range skills {
		if err := s.check(); err != nil {
			return fmt.Errorf("skill %q: %w", s.Name, err)
		}
		if names["skill/"+s.Name] {
			return fmt.Errorf("skill %q is listed twice", s.Name)
		}
		names["skill/"+s.Name] = true
	}
	for _, s := range servers {
		if err := s.check(); err != nil {
			return fmt.Errorf("server %q: %w", s.Name, err)
		}
		if names["server/"+s.Name] {
			return fmt.Errorf("server %q is listed twice", s.Name)
		}
		names["server/"+s.Name] = true
	}
	c.skills = append([]Skill{}, skills...)
	c.servers = append([]Server{}, servers...)
	sort.Slice(c.skills, func(i, j int) bool { return c.skills[i].Name < c.skills[j].Name })
	sort.Slice(c.servers, func(i, j int) bool { return c.servers[i].Name < c.servers[j].Name })
	return nil
}

// LoadMore reads skills.json and servers.json from a folder. Either may be
// missing.
func (c *Catalog) LoadMore(folder string) error {
	var skills []Skill
	var servers []Server
	for name, into := range map[string]any{"skills.json": &skills, "servers.json": &servers} {
		path := filepath.Join(folder, name)
		data, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if err := json.Unmarshal(data, into); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	}
	return c.AddMore(skills, servers)
}

// Index is all a client reads: one answer for the whole store.
type Index struct {
	Plugins []Plugin `json:"plugins"`
	Skills  []Skill  `json:"skills"`
	Servers []Server `json:"servers"`
}

func (c *Catalog) index() Index {
	return Index{
		Plugins: c.Search(""),
		Skills:  append([]Skill{}, c.skills...),
		Servers: append([]Server{}, c.servers...),
	}
}

// skillFile is where a listed file of a skill lies under the packages
// folder, or "" when it is not listed.
func (c *Catalog) skillFile(name, file string) string {
	for _, s := range c.skills {
		if s.Name != name {
			continue
		}
		for _, f := range s.Files {
			if f.Name == file {
				return filepath.Join("skills", s.Name, s.Version, filepath.FromSlash(f.Name))
			}
		}
	}
	return ""
}
