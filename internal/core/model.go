// Package core parses spec pages, lints them, and checks platform tests against them.
package core

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// SpecDirs maps the folders under spec/ to page kinds, in build order (bottom-up),
// which is also the order criteria are listed in reports.
var SpecDirs = []struct{ Dir, Kind string }{
	{"api", "api"},
	{"components", "component"},
	{"features", "feature"},
}

// Criterion is one verifiable rule with a stable ID.
type Criterion struct {
	ID     string
	Prefix string
	Num    int
	Text   string
	Page   string // path relative to the project root
	Line   int
	Attrs  map[string]string
	Owners []string // roles and groups as written
	Links  []string // [[link]] targets in the criterion text
}

// Removed reports whether the criterion is retired.
func (c *Criterion) Removed() bool { return c.Attrs["status"] == "removed" }

type Link struct {
	Target string
	Line   int
}

type Page struct {
	Path       string
	Kind       string
	Title      string
	Prefix     string
	Criteria   []*Criterion
	Links      []Link
	Operations []string // "GET /cart" lines declared by API pages
	Stray      []Link   // criterion-like lines outside criteria sections (Target holds the line)

	HasUsedBy   bool
	UsedBy      []string // non-blank lines of the "## Used by" section
	UsedByStart int      // line indexes [start, end) of that section's body
	UsedByEnd   int
}

// Issues collects problems. Errors fail the command; warnings don't.
type Issues struct {
	Errors   []string `json:"errors"`
	Warnings []string `json:"warnings"`
}

func (i *Issues) Errorf(format string, a ...any) {
	i.Errors = append(i.Errors, fmt.Sprintf(format, a...))
}
func (i *Issues) Warnf(format string, a ...any) {
	i.Warnings = append(i.Warnings, fmt.Sprintf(format, a...))
}

// ConfigFile is the project config at the root, next to spec/.
const ConfigFile = "verity.json"

// ClientsGroup is the built-in owner group. It is always a valid owner, even before
// any client platform exists, so the spec can be written before the code.
const ClientsGroup = "clients"

// Stacks verity knows how to run in CI.
var Stacks = []string{"go", "node", "gradle", "xcode", "custom"}

// Platform is one top-level folder that implements part of the spec.
type Platform struct {
	Name    string   `json:"name"`
	Stack   string   `json:"stack"`             // go | node | gradle | xcode | custom
	Groups  []string `json:"groups,omitempty"`  // owner groups it belongs to, e.g. ["clients"]
	Test    string   `json:"test,omitempty"`    // overrides the stack's CI test command (run in the platform folder)
	Results string   `json:"results,omitempty"` // overrides the stack's results path (relative to the project root)
	Scheme  string   `json:"scheme,omitempty"`  // xcode only: the scheme to test (default "App")
}

// Config is verity.json: the project's platforms and the ID-like prefixes to ignore.
// There are no default platforms; `verity init-platform` adds them.
type Config struct {
	Platforms      []Platform `json:"platforms"`
	IgnorePrefixes []string   `json:"ignore_prefixes,omitempty"`
	// Pending lists, per platform, criteria it owns but has no test for yet. A missing
	// test that is pending is reported but isn't an error. The list may only shrink:
	// see CheckAgainst.
	Pending map[string][]string `json:"pending,omitempty"`
}

// IsPending reports whether a platform may be missing a test for the criterion for now.
func (c Config) IsPending(platform, id string) bool {
	return slices.Contains(c.Pending[platform], id)
}

// LoadConfig reads <root>/verity.json. Unknown fields are errors, so typos surface.
func LoadConfig(root string) (Config, error) {
	var cfg Config
	if _, err := os.Stat(filepath.Join(root, "spec", "spec.json")); err == nil {
		return cfg, fmt.Errorf("spec/spec.json is no longer used: platforms live in %s at the project root (see `verity conventions`)", ConfigFile)
	}
	data, err := os.ReadFile(filepath.Join(root, ConfigFile))
	if err != nil {
		return cfg, fmt.Errorf("%s: %w", ConfigFile, err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return cfg, fmt.Errorf("%s: %w", ConfigFile, err)
	}
	if cfg.Platforms == nil {
		cfg.Platforms = []Platform{}
	}
	return cfg, nil
}

// Save writes verity.json.
func (c Config) Save(root string) error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(root, ConfigFile), append(data, '\n'), 0o644)
}

var nameRe = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// Validate reports config problems as lint errors.
func (c Config) Validate(iss *Issues) {
	seen := map[string]bool{}
	groups := map[string]bool{ClientsGroup: true}
	for _, p := range c.Platforms {
		for _, g := range p.Groups {
			groups[g] = true
		}
	}
	for _, p := range c.Platforms {
		switch {
		case !nameRe.MatchString(p.Name):
			iss.Errorf("%s: platform name '%s' must be lowercase letters, digits and hyphens", ConfigFile, p.Name)
		case seen[p.Name]:
			iss.Errorf("%s: platform '%s' is listed twice", ConfigFile, p.Name)
		case groups[p.Name]:
			iss.Errorf("%s: '%s' is both a platform and a group", ConfigFile, p.Name)
		case p.Name == "spec" || p.Name == "tools":
			iss.Errorf("%s: '%s' is reserved and can't be a platform", ConfigFile, p.Name)
		}
		seen[p.Name] = true
		if !slices.Contains(Stacks, p.Stack) {
			iss.Errorf("%s: platform '%s' stack '%s' is not one of %s", ConfigFile, p.Name, p.Stack, strings.Join(Stacks, ", "))
		}
		if p.Stack == "custom" && (p.Test == "" || p.Results == "") {
			iss.Errorf("%s: platform '%s' has stack 'custom', which needs 'test' and 'results'", ConfigFile, p.Name)
		}
		for _, g := range p.Groups {
			if !nameRe.MatchString(g) {
				iss.Errorf("%s: group name '%s' must be lowercase letters, digits and hyphens", ConfigFile, g)
			}
		}
	}
	for _, ip := range c.IgnorePrefixes {
		if !regexp.MustCompile(`^[A-Z]+$`).MatchString(ip) {
			iss.Errorf("%s: ignore_prefixes entry '%s' must be uppercase letters, as it appears in test names (e.g. UTF, HTTP)", ConfigFile, ip)
		}
	}
}

// Names lists the platforms in config order.
func (c Config) Names() []string {
	out := make([]string, len(c.Platforms))
	for i, p := range c.Platforms {
		out[i] = p.Name
	}
	return out
}

// Platform finds a platform by name.
func (c Config) Platform(name string) (Platform, bool) {
	for _, p := range c.Platforms {
		if p.Name == name {
			return p, true
		}
	}
	return Platform{}, false
}

// IsGroup reports whether name is an owner group ("clients" always is).
func (c Config) IsGroup(name string) bool {
	if name == ClientsGroup {
		return true
	}
	for _, p := range c.Platforms {
		if slices.Contains(p.Groups, name) {
			return true
		}
	}
	return false
}

// Expand turns an owner term into the platforms it stands for.
func (c Config) Expand(owner string) []string {
	if !c.IsGroup(owner) {
		return []string{owner}
	}
	var out []string
	for _, p := range c.Platforms {
		if slices.Contains(p.Groups, owner) {
			out = append(out, p.Name)
		}
	}
	return out
}

// Owns reports whether platform must implement and test the criterion.
func (c Config) Owns(cr *Criterion, platform string) bool {
	if cr.Removed() {
		return false
	}
	for _, o := range cr.Owners {
		if slices.Contains(c.Expand(o), platform) {
			return true
		}
	}
	return false
}

// IsOwnerTerm reports whether name is a platform or a group.
func (c Config) IsOwnerTerm(name string) bool {
	_, isPlatform := c.Platform(name)
	return isPlatform || c.IsGroup(name)
}

// Ignored reports whether a normalized ID-like prefix (e.g. "UTF") is in the ignore list.
func (c Config) Ignored(prefix string) bool {
	return slices.Contains(c.IgnorePrefixes, prefix)
}
