package core

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
)

var (
	prefixRe = regexp.MustCompile(`^[A-Z]+(?:-[A-Z]+)*$`)
	opRe     = regexp.MustCompile(`(?i)^(GET|PUT|POST|PATCH|DELETE|HEAD|OPTIONS)\s+(/\S*)$`)
	levels   = []string{"unit", "component", "contract", "integration", "flow", "e2e"}
	statuses = []string{"removed"}
)

// Lint checks the spec against CONVENTIONS.md. With strict, a stale "Used by" is an error.
func Lint(s *Spec, iss *Issues, strict bool) {
	s.Config.Validate(iss)
	titles := map[string]string{}
	prefixes := map[string]string{}
	normPrefixes := map[string]string{}
	seen := map[string]string{}

	for _, p := range s.Pages {
		switch {
		case p.Title == "":
			iss.Errorf("%s: missing '# Title' line", p.Path)
		case titles[p.Title] != "":
			iss.Errorf("%s: title '%s' is already used by %s", p.Path, p.Title, titles[p.Title])
		default:
			titles[p.Title] = p.Path
		}
		for _, st := range p.Stray {
			iss.Warnf("%s:%d: looks like a criterion but is outside '## Acceptance criteria' and '## Flow: ...' sections, so it is not one: %s",
				p.Path, st.Line, st.Target)
		}

		switch {
		case p.Prefix == "":
			iss.Errorf("%s: missing 'id: PREFIX' line under the title", p.Path)
		case !prefixRe.MatchString(p.Prefix):
			iss.Errorf("%s: prefix '%s' must be uppercase letters joined by hyphens", p.Path, p.Prefix)
		case prefixes[p.Prefix] != "":
			iss.Errorf("%s: prefix '%s' is already used by %s", p.Path, p.Prefix, prefixes[p.Prefix])
		default:
			prefixes[p.Prefix] = p.Path
			norm := strings.ReplaceAll(p.Prefix, "-", "")
			if other := normPrefixes[norm]; other != "" {
				iss.Errorf("%s: prefix '%s' collides with '%s' once hyphens are dropped from test names", p.Path, p.Prefix, other)
			}
			normPrefixes[norm] = p.Prefix
		}

		for _, c := range p.Criteria {
			where := fmt.Sprintf("%s:%d", p.Path, c.Line)
			if p.Prefix != "" && c.Prefix != p.Prefix {
				iss.Errorf("%s: %s does not use this page's prefix '%s'", where, c.ID, p.Prefix)
			}
			if prev := seen[c.ID]; prev != "" {
				iss.Errorf("%s: %s is already defined at %s", where, c.ID, prev)
			} else {
				seen[c.ID] = where
			}
			if c.Num < 1 {
				iss.Errorf("%s: criterion numbers start at 1", where)
			}
			keys := make([]string, 0, len(c.Attrs))
			for k := range c.Attrs {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, key := range keys {
				val := c.Attrs[key]
				switch {
				case key == "owner":
					for _, name := range c.Owners {
						if !s.Config.IsOwnerTerm(name) {
							iss.Errorf("%s: %s owner '%s' is not a platform in %s or a group; add it with `verity init-platform %s`",
								where, c.ID, name, ConfigFile, name)
						}
					}
				case key == "level":
					if !slices.Contains(levels, val) {
						iss.Errorf("%s: %s level '%s' is not one of %s", where, c.ID, val, strings.Join(levels, ", "))
					}
				case key == "status":
					if !slices.Contains(statuses, val) {
						iss.Errorf("%s: %s status '%s' is not one of %s", where, c.ID, val, strings.Join(statuses, ", "))
					}
				case key == "replaced_by":
					if !c.Removed() {
						iss.Errorf("%s: %s has replaced_by but is not 'status: removed'", where, c.ID)
					}
				case !nameRe.MatchString(key) || s.Config.IsGroup(key):
					iss.Errorf("%s: %s has unknown attribute '%s'", where, c.ID, key)
				default:
					if _, ok := s.Config.Platform(key); !ok {
						// Notes for a platform that is planned but not added yet are allowed (e.g. ios before ios/ exists).
						iss.Warnf("%s: %s has a note for '%s', which is not a platform in %s (yet). A typo, or run `verity init-platform %s`",
							where, c.ID, key, ConfigFile, key)
					}
				}
			}
			if !c.Removed() && len(c.Owners) == 0 {
				iss.Errorf("%s: %s has no owner", where, c.ID)
			}
			if c.Text == "" {
				iss.Errorf("%s: %s has no text", where, c.ID)
			}
		}
	}

	for _, c := range s.Ordered() {
		target := c.Attrs["replaced_by"]
		if target == "" {
			continue
		}
		where := fmt.Sprintf("%s:%d", c.Page, c.Line)
		switch r := s.Criteria[target]; {
		case r == nil:
			iss.Errorf("%s: %s replaced_by '%s', which does not exist", where, c.ID, target)
		case r.Removed():
			iss.Errorf("%s: %s replaced_by '%s', which is itself removed", where, c.ID, target)
		}
	}
	checkPending(s, iss)
	for _, ip := range s.Config.IgnorePrefixes {
		if other := normPrefixes[ip]; other != "" {
			iss.Errorf("%s: ignore_prefixes entry '%s' is the spec prefix '%s'; tests for it would be ignored", ConfigFile, ip, other)
		}
	}

	byTitle := s.ByTitle()
	for _, p := range s.Pages {
		for _, l := range p.Links {
			if byTitle[l.Target] == nil {
				iss.Errorf("%s:%d: link [[%s]] does not resolve to any page title", p.Path, l.Line, l.Target)
			}
		}
	}

	checkOperations(s, iss)
	checkUsedBy(s, iss, strict)
}

func checkOperations(s *Spec, iss *Issues) {
	var oa []string
	loaded := false
	for _, p := range s.Pages {
		for _, op := range p.Operations {
			if !loaded {
				data, _ := os.ReadFile(filepath.Join(s.Dir, "api", "openapi.yaml"))
				oa, loaded = splitLines(string(data)), true
			}
			m := opRe.FindStringSubmatch(op)
			if m == nil {
				iss.Errorf("%s: openapi operation '%s' should look like 'GET /path'", p.Path, op)
				continue
			}
			if !openapiHas(oa, strings.ToLower(m[1]), m[2]) {
				iss.Errorf("%s: '%s' is not defined in spec/api/openapi.yaml", p.Path, op)
			}
		}
	}
}

// openapiHas finds `paths: /path: method:` at the text level, so no YAML library is needed.
func openapiHas(lines []string, method, path string) bool {
	keys := []string{path + ":", "'" + path + "':", `"` + path + `":`}
	indentOf := func(s string) int { return len(s) - len(strings.TrimLeft(s, " ")) }
	for i, line := range lines {
		if !slices.Contains(keys, strings.TrimSpace(line)) {
			continue
		}
		indent := indentOf(line)
		for _, next := range lines[i+1:] {
			t := strings.TrimSpace(next)
			if t == "" || strings.HasPrefix(t, "#") {
				continue
			}
			if indentOf(next) <= indent {
				break
			}
			if strings.HasPrefix(t, method+":") {
				return true
			}
		}
	}
	return false
}

// DeriveUsedBy returns, for each component and API page, the "## Used by" lines its incoming links imply.
func DeriveUsedBy(s *Spec) map[string][]string {
	out := map[string][]string{}
	for _, target := range s.Pages {
		if (target.Kind != "component" && target.Kind != "api") || target.Title == "" {
			continue
		}
		users := map[string][]string{}
		for _, p := range s.Pages {
			if p == target || p.Title == "" {
				continue
			}
			for _, c := range p.Criteria {
				if !c.Removed() && slices.Contains(c.Links, target.Title) {
					users[p.Title] = append(users[p.Title], c.ID)
				}
			}
		}
		titles := make([]string, 0, len(users))
		for t := range users {
			titles = append(titles, t)
		}
		sort.Strings(titles)
		lines := []string{}
		for _, t := range titles {
			lines = append(lines, fmt.Sprintf("- [[%s]] %s", t, strings.Join(users[t], ", ")))
		}
		out[target.Path] = lines
	}
	return out
}

func usedByStale(p *Page, expected []string) bool {
	if !p.HasUsedBy && len(expected) == 0 {
		return false
	}
	return !slices.Equal(p.UsedBy, expected) && !(len(p.UsedBy) == 0 && len(expected) == 0)
}

func checkUsedBy(s *Spec, iss *Issues, strict bool) {
	say := iss.Warnf
	if strict {
		say = iss.Errorf
	}
	derived := DeriveUsedBy(s)
	for _, p := range s.Pages {
		expected, ok := derived[p.Path]
		if !ok || !usedByStale(p, expected) {
			continue
		}
		want := strings.Join(expected, "; ")
		if want == "" {
			want = "nothing"
		}
		say("%s: '## Used by' is stale; run `verity used-by --write` (expected: %s)", p.Path, want)
	}
}

// WriteUsedBy rewrites stale "## Used by" sections and returns the pages it changed.
func WriteUsedBy(s *Spec) ([]string, error) {
	var changed []string
	derived := DeriveUsedBy(s)
	for _, p := range s.Pages {
		expected, ok := derived[p.Path]
		if !ok || !usedByStale(p, expected) {
			continue
		}
		path := filepath.Join(s.Root, filepath.FromSlash(p.Path))
		data, err := os.ReadFile(path)
		if err != nil {
			return changed, err
		}
		lines := splitLines(string(data))
		if p.HasUsedBy {
			block := append(append([]string{""}, expected...), "")
			lines = slices.Concat(lines[:p.UsedByStart], block, lines[p.UsedByEnd:])
		} else {
			for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
				lines = lines[:len(lines)-1]
			}
			lines = append(append(lines, "", "## Used by", ""), expected...)
		}
		text := strings.TrimRight(strings.Join(lines, "\n"), "\n") + "\n"
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			return changed, err
		}
		changed = append(changed, p.Path)
	}
	return changed, nil
}

// CheckAgainst enforces "never renumber, never reuse" by comparing with the spec at a git ref.
func CheckAgainst(s *Spec, ref string, iss *Issues) {
	git := func(args ...string) (string, error) {
		cmd := exec.Command("git", append([]string{"-C", s.Root}, args...)...)
		out, err := cmd.Output()
		if ee, ok := err.(*exec.ExitError); ok {
			return "", fmt.Errorf("%s", strings.TrimSpace(string(ee.Stderr)))
		}
		return string(out), err
	}
	var dirs []string
	for _, d := range SpecDirs {
		dirs = append(dirs, "spec/"+d.Dir)
	}
	list, err := git(append([]string{"ls-tree", "-r", "--name-only", ref, "--"}, dirs...)...)
	if err != nil {
		iss.Errorf("--against %s: %v", ref, err)
		return
	}
	var files []SourceFile
	for _, rel := range strings.Fields(list) {
		if !strings.HasSuffix(rel, ".md") {
			continue
		}
		kind := ""
		for _, d := range SpecDirs {
			if strings.HasPrefix(rel, "spec/"+d.Dir+"/") {
				kind = d.Kind
			}
		}
		text, err := git("show", ref+":"+rel)
		if err != nil {
			iss.Errorf("--against %s: %v", ref, err)
			return
		}
		files = append(files, SourceFile{rel, kind, text})
	}
	old := FromFiles(files, &Issues{})
	if data, err := git("show", ref+":"+ConfigFile); err == nil {
		var oldCfg Config
		if json.Unmarshal([]byte(data), &oldCfg) == nil {
			checkPendingShrinks(s, old, oldCfg, ref, iss)
		}
	}
	for _, c := range old.Ordered() {
		now := s.Criteria[c.ID]
		switch {
		case now == nil:
			iss.Errorf("%s existed in %s (%s) but is gone. Mark it 'status: removed' instead of deleting it; IDs are never renumbered", c.ID, ref, c.Page)
		case c.Removed() && !now.Removed():
			iss.Errorf("%s:%d: %s was removed in %s; IDs are never reused. Give the new rule the next free number", now.Page, now.Line, c.ID, ref)
		}
	}
}

// checkPending keeps verity.json's pending lists pointing at criteria the platform still owns.
func checkPending(s *Spec, iss *Issues) {
	platforms := make([]string, 0, len(s.Config.Pending))
	for p := range s.Config.Pending {
		platforms = append(platforms, p)
	}
	sort.Strings(platforms)
	for _, p := range platforms {
		if _, ok := s.Config.Platform(p); !ok {
			iss.Errorf("%s: pending lists '%s', which is not a platform", ConfigFile, p)
			continue
		}
		seen := map[string]bool{}
		for _, id := range s.Config.Pending[p] {
			c := s.Criteria[id]
			switch {
			case seen[id]:
				iss.Errorf("%s: pending for %s lists %s twice", ConfigFile, p, id)
			case c == nil:
				iss.Errorf("%s: pending for %s lists %s, which does not exist (`verity pending prune`)", ConfigFile, p, id)
			case c.Removed():
				iss.Errorf("%s: pending for %s lists %s, which is removed (`verity pending prune`)", ConfigFile, p, id)
			case !s.Config.Owns(c, p):
				iss.Errorf("%s: pending for %s lists %s, which %s doesn't own (`verity pending prune`)", ConfigFile, p, id, p)
			}
			seen[id] = true
		}
	}
}

// checkPendingShrinks enforces that pending lists only get shorter. A platform may add a
// pending entry only for something it didn't have to implement at ref: a new criterion, a
// new platform, or a criterion it didn't own then. Anything it already owned stays required.
func checkPendingShrinks(s, old *Spec, oldCfg Config, ref string, iss *Issues) {
	platforms := make([]string, 0, len(s.Config.Pending))
	for p := range s.Config.Pending {
		platforms = append(platforms, p)
	}
	sort.Strings(platforms)
	for _, p := range platforms {
		if _, existed := oldCfg.Platform(p); !existed {
			continue
		}
		for _, id := range s.Config.Pending[p] {
			oc := old.Criteria[id]
			if oc == nil || oc.Removed() || !oldCfg.Owns(oc, p) || oldCfg.IsPending(p, id) {
				continue
			}
			iss.Errorf("%s: %s is pending for %s, but %s already had to implement it at %s. Pending can only shrink: "+
				"add a test instead", ConfigFile, id, p, p, ref)
		}
	}
}
