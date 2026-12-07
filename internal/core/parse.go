package core

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	critRe      = regexp.MustCompile(`^- ([A-Z]+(?:-[A-Z]+)*)-(\d+):\s*(.*)$`)
	looseCritRe = regexp.MustCompile(`^- [A-Z][A-Z0-9-]*\d+\s*:`)
	attrRe      = regexp.MustCompile(`^\s{2,}([a-z][a-z_-]*):\s*(.*)$`)
	linkRe      = regexp.MustCompile(`\[\[([^\]]+)\]\]`)
	idLineRe    = regexp.MustCompile(`^id:\s*(\S+)\s*$`)
	openapiRe   = regexp.MustCompile(`^openapi:\s*(.+)$`)
	ownerTermRe = regexp.MustCompile(`^([a-z][a-z_-]*)\s*(?:\((.*)\))?$`)
)

func splitLines(text string) []string {
	return strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
}

// ParsePage reads one markdown page. rel is its path relative to the project root.
func ParsePage(rel, kind, text string, iss *Issues) *Page {
	p := &Page{Path: rel, Kind: kind}
	lines := splitLines(text)
	inFence := false
	section := ""
	var cur *Criterion
	for i, raw := range lines {
		n := i + 1
		if strings.HasPrefix(strings.TrimLeft(raw, " \t"), "```") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		for _, m := range linkRe.FindAllStringSubmatch(raw, -1) {
			p.Links = append(p.Links, Link{strings.TrimSpace(m[1]), n})
		}
		if strings.HasPrefix(raw, "# ") && p.Title == "" {
			p.Title = strings.TrimSpace(raw[2:])
			continue
		}
		if strings.HasPrefix(raw, "## ") {
			if section == "used by" {
				p.UsedByEnd = i
			}
			section = strings.ToLower(strings.TrimSpace(raw[3:]))
			cur = nil
			if section == "used by" {
				p.HasUsedBy, p.UsedBy = true, nil
				p.UsedByStart, p.UsedByEnd = i+1, len(lines)
			}
			continue
		}
		if section == "used by" {
			if t := strings.TrimSpace(raw); t != "" {
				p.UsedBy = append(p.UsedBy, t)
			}
			continue
		}
		inCriteria := section == "acceptance criteria" || strings.HasPrefix(section, "flow:")
		if len(p.Criteria) == 0 {
			if m := idLineRe.FindStringSubmatch(raw); m != nil && p.Prefix == "" {
				p.Prefix = m[1]
				continue
			}
			if m := openapiRe.FindStringSubmatch(raw); m != nil {
				for _, op := range strings.Split(m[1], ",") {
					if op = strings.TrimSpace(op); op != "" {
						p.Operations = append(p.Operations, op)
					}
				}
				continue
			}
		}
		if !inCriteria {
			// Criteria are read only from "## Acceptance criteria" and "## Flow: ..." sections.
			if critRe.MatchString(raw) || looseCritRe.MatchString(raw) {
				p.Stray = append(p.Stray, Link{strings.TrimSpace(raw), n})
			}
			continue
		}
		if m := critRe.FindStringSubmatch(raw); m != nil {
			num, _ := strconv.Atoi(m[2])
			body := strings.TrimSpace(m[3])
			cur = &Criterion{
				ID: fmt.Sprintf("%s-%d", m[1], num), Prefix: m[1], Num: num, Text: body,
				Page: rel, Line: n, Attrs: map[string]string{},
			}
			for _, l := range linkRe.FindAllStringSubmatch(body, -1) {
				cur.Links = append(cur.Links, strings.TrimSpace(l[1]))
			}
			p.Criteria = append(p.Criteria, cur)
			continue
		}
		if looseCritRe.MatchString(raw) {
			iss.Errorf("%s:%d: malformed criterion ID (expected '- PREFIX-N: text'): %s", rel, n, strings.TrimSpace(raw))
			cur = nil
			continue
		}
		if m := attrRe.FindStringSubmatch(raw); m != nil && cur != nil {
			key, val := m[1], strings.TrimSpace(m[2])
			if _, dup := cur.Attrs[key]; dup {
				iss.Errorf("%s:%d: %s has '%s' twice", rel, n, cur.ID, key)
			}
			cur.Attrs[key] = val
			continue
		}
		if strings.TrimSpace(raw) != "" && !strings.HasPrefix(raw, " ") {
			cur = nil
		}
	}
	return p
}

// OwnerTerms splits "backend (enforce), clients (prevent via QP-3)" into names.
func OwnerTerms(value string) []string {
	var terms []string
	depth, start := 0, 0
	for i, ch := range value {
		switch ch {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				terms = append(terms, value[start:i])
				start = i + 1
			}
		}
	}
	terms = append(terms, value[start:])
	var names []string
	for _, t := range terms {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		if m := ownerTermRe.FindStringSubmatch(t); m != nil {
			names = append(names, m[1])
		} else {
			names = append(names, t)
		}
	}
	return names
}

// Spec is every page under <root>/spec.
type Spec struct {
	Root     string // project root
	Dir      string // <root>/spec
	Config   Config
	Pages    []*Page
	Criteria map[string]*Criterion
}

// SourceFile is one spec page's path (relative to the project root) and contents.
type SourceFile struct{ Rel, Kind, Text string }

// Load parses the project's config and the spec under root/spec.
func Load(root string, iss *Issues) (*Spec, error) {
	dir := filepath.Join(root, "spec")
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return nil, fmt.Errorf("no spec/ folder in %s", root)
	}
	cfg, err := LoadConfig(root)
	if err != nil {
		return nil, err
	}
	var files []SourceFile
	for _, d := range SpecDirs {
		base := filepath.Join(dir, d.Dir)
		var paths []string
		_ = filepath.WalkDir(base, func(path string, e fs.DirEntry, err error) error {
			if err == nil && !e.IsDir() && strings.HasSuffix(path, ".md") {
				paths = append(paths, path)
			}
			return nil
		})
		sort.Strings(paths)
		for _, path := range paths {
			data, err := os.ReadFile(path)
			if err != nil {
				return nil, err
			}
			rel, _ := filepath.Rel(root, path)
			files = append(files, SourceFile{filepath.ToSlash(rel), d.Kind, string(data)})
		}
	}
	s := FromFiles(files, iss)
	s.Root, s.Dir, s.Config = root, dir, cfg
	return s, nil
}

// FromFiles builds a Spec from page sources (used for the working tree and for git refs).
func FromFiles(files []SourceFile, iss *Issues) *Spec {
	s := &Spec{Criteria: map[string]*Criterion{}}
	for _, f := range files {
		p := ParsePage(f.Rel, f.Kind, f.Text, iss)
		for _, c := range p.Criteria {
			c.Owners = OwnerTerms(c.Attrs["owner"])
			if _, seen := s.Criteria[c.ID]; !seen {
				s.Criteria[c.ID] = c
			}
		}
		s.Pages = append(s.Pages, p)
	}
	return s
}

// ByTitle indexes pages by their "# Title".
func (s *Spec) ByTitle() map[string]*Page {
	m := map[string]*Page{}
	for _, p := range s.Pages {
		if p.Title != "" {
			m[p.Title] = p
		}
	}
	return m
}

// Ordered returns criteria in page order.
func (s *Spec) Ordered() []*Criterion {
	var out []*Criterion
	seen := map[string]bool{}
	for _, p := range s.Pages {
		for _, c := range p.Criteria {
			if !seen[c.ID] {
				seen[c.ID] = true
				out = append(out, c)
			}
		}
	}
	return out
}

// FindRoot walks up from dir to the first folder that contains verity.json.
func FindRoot(dir string) (string, error) {
	dir, _ = filepath.Abs(dir)
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, ConfigFile)); err == nil {
			return d, nil
		}
		if filepath.Dir(d) == d {
			return "", fmt.Errorf("no %s in %s or any folder above it; run `verity init <name>` to create a project, or pass --root", ConfigFile, dir)
		}
	}
}
