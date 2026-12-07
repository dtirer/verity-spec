// Package scaffold creates projects and keeps their generated files (the CI workflow and
// the generated blocks of CLAUDE.md files) in step with the installed version of verity.
package scaffold

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/template"

	"github.com/dtirer/verity-spec/internal/core"
)

// ToolModule is verity's module path; projects pin it as a Go tool dependency.
const ToolModule = "github.com/dtirer/verity-spec"

const (
	blockBegin   = "<!-- verity:generated:begin. `verity sync` rewrites this block; edit outside it. -->"
	blockEnd     = "<!-- verity:generated:end -->"
	WorkflowPath = ".github/workflows/verity.yml"
)

// ---------------------------------------------------------------- init

// InitOptions configure `verity init`.
type InitOptions struct {
	Module    string // Go module name for the project's root go.mod (default: folder name)
	LocalTool string // path from the project to a verity-spec checkout, e.g. ../verity-spec
	Version   string // verity's version when installed from a tag ("" if unknown)
}

// Init creates a project skeleton in dir. It refuses a folder that has files in it.
func Init(dir string, opt InitOptions) ([]string, error) {
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		return nil, fmt.Errorf("%s already exists and is not empty", dir)
	}
	if opt.Module == "" {
		abs, _ := filepath.Abs(dir)
		opt.Module = filepath.Base(abs)
	}
	files := map[string]string{
		"spec/features/.gitkeep":   "",
		"spec/components/.gitkeep": "",
		"spec/api/openapi.yaml":    starterOpenAPI,
		".gitignore":               "verity-results/\nnode_modules/\n.DS_Store\n",
		"README.md":                fmt.Sprintf(readmeTmpl, opt.Module),
		"go.mod":                   goMod(opt),
	}
	var created []string
	for _, rel := range sortedKeys(files) {
		if err := write(dir, rel, files[rel]); err != nil {
			return created, err
		}
		created = append(created, rel)
	}
	if err := (core.Config{Platforms: []core.Platform{}}).Save(dir); err != nil {
		return created, err
	}
	created = append(created, core.ConfigFile)
	synced, err := Sync(dir, false)
	return append(created, synced...), err
}

func goMod(opt InitOptions) string {
	var b strings.Builder
	// 1.26 is the default Go on GitHub's ubuntu runners, so CI's setup-go uses it without downloading.
	fmt.Fprintf(&b, "module %s\n\ngo 1.26\n", opt.Module)
	switch {
	case opt.LocalTool != "":
		// The tool's source lives in the project while it changes often. Same command as later: go tool verity.
		fmt.Fprintf(&b, "\ntool %s/cmd/verity\n\nrequire %s v0.0.0-00010101000000-000000000000\n\nreplace %s => %s\n",
			ToolModule, ToolModule, ToolModule, opt.LocalTool)
	case opt.Version != "":
		// The version that ran `verity init` is the one the project pins. go.sum comes from
		// `go get -tool`, which the init command runs next.
		fmt.Fprintf(&b, "\ntool %s/cmd/verity\n\nrequire %s %s\n", ToolModule, ToolModule, opt.Version)
	}
	return b.String()
}

// ---------------------------------------------------------------- init-platform

// PlatformOptions configure `verity init-platform`.
type PlatformOptions struct {
	Stack  string // "" picks a default from the name
	Server *bool  // nil picks from the name: only "backend" is a server
	Groups []string
}

// DefaultStack guesses a platform's stack from its name.
func DefaultStack(name string) string {
	switch name {
	case "backend", "api", "server":
		return "go"
	case "web", "desktop", "admin":
		return "node"
	case "android":
		return "gradle"
	case "ios", "macos":
		return "xcode"
	}
	return ""
}

// InitPlatform adds a platform to verity.json, marks every criterion it owns as pending
// (it has no tests yet, and CI shouldn't fail for that), creates its folder, and syncs.
// It returns the platform, its pending IDs and the files it wrote.
func InitPlatform(root, name string, opt PlatformOptions) (core.Platform, []string, []string, error) {
	p, changed, err := addPlatform(root, name, opt)
	if err != nil {
		return p, nil, changed, err
	}
	s, err := core.Load(root, &core.Issues{})
	if err != nil {
		return p, nil, changed, err
	}
	var owned []string
	for _, c := range s.Ordered() {
		if s.Config.Owns(c, name) {
			owned = append(owned, c.ID)
		}
	}
	if len(owned) > 0 {
		if _, err := core.PendingAdd(s, owned, []string{name}); err != nil {
			return p, nil, changed, err
		}
		if err := s.Config.Save(root); err != nil {
			return p, nil, changed, err
		}
	}
	more, err := Sync(root, false)
	return p, owned, append(changed, more...), err
}

func addPlatform(root, name string, opt PlatformOptions) (core.Platform, []string, error) {
	cfg, err := core.LoadConfig(root)
	if err != nil {
		return core.Platform{}, nil, err
	}
	if _, ok := cfg.Platform(name); ok {
		return core.Platform{}, nil, fmt.Errorf("'%s' is already a platform; run `verity sync` to regenerate its files", name)
	}
	stack := opt.Stack
	if stack == "" {
		stack = DefaultStack(name)
	}
	if stack == "" {
		return core.Platform{}, nil, fmt.Errorf("no default stack for '%s'; pass --stack (%s)", name, strings.Join(core.Stacks, ", "))
	}
	server := name == "backend" || name == "api" || name == "server"
	if opt.Server != nil {
		server = *opt.Server
	}
	p := core.Platform{Name: name, Stack: stack}
	if !server {
		p.Groups = append(p.Groups, core.ClientsGroup)
	}
	for _, g := range opt.Groups {
		if !slices.Contains(p.Groups, g) {
			p.Groups = append(p.Groups, g)
		}
	}
	cfg.Platforms = append(cfg.Platforms, p)
	iss := &core.Issues{}
	cfg.Validate(iss)
	if len(iss.Errors) > 0 {
		return p, nil, fmt.Errorf("%s", strings.Join(iss.Errors, "; "))
	}
	if err := cfg.Save(root); err != nil {
		return p, nil, err
	}
	return p, []string{core.ConfigFile}, nil
}

// ---------------------------------------------------------------- sync

// Sync regenerates the CI workflow and the generated blocks of the root and platform
// CLAUDE.md files. With check, it writes nothing and returns the files that are stale.
func Sync(root string, check bool) ([]string, error) {
	cfg, err := core.LoadConfig(root)
	if err != nil {
		return nil, err
	}
	want := map[string]string{}
	rootBlock, err := render(rootClaudeTmpl, map[string]any{"Platforms": describePlatforms(cfg)})
	if err != nil {
		return nil, err
	}
	want["CLAUDE.md"] = mergeBlock(read(root, "CLAUDE.md"), rootBlock, rootClaudeTail)
	for _, p := range cfg.Platforms {
		block, err := render(platformClaudeTmpl, map[string]any{
			"Name": p.Name, "OwnerTags": ownerTags(p), "CI": ciLine(p),
		})
		if err != nil {
			return nil, err
		}
		rel := p.Name + "/CLAUDE.md"
		want[rel] = mergeBlock(read(root, rel), block, platformClaudeTail)
	}
	want[WorkflowPath] = Workflow(cfg)

	var changed []string
	for _, rel := range sortedKeys(want) {
		if read(root, rel) == want[rel] {
			continue
		}
		changed = append(changed, rel)
		if !check {
			if err := write(root, rel, want[rel]); err != nil {
				return changed, err
			}
		}
	}
	return changed, nil
}

// mergeBlock puts block between the markers in existing, or in front of it, leaving the rest alone.
func mergeBlock(existing, block, tail string) string {
	full := blockBegin + "\n" + strings.TrimRight(block, "\n") + "\n" + blockEnd + "\n"
	if existing == "" {
		return full + tail
	}
	b := strings.Index(existing, blockBegin)
	e := strings.Index(existing, blockEnd)
	if b >= 0 && e > b {
		after := existing[e+len(blockEnd):]
		after = strings.TrimPrefix(after, "\n")
		return existing[:b] + full + after
	}
	return full + "\n" + existing
}

func ownerTags(p core.Platform) string {
	tags := []string{"`owner: " + p.Name + "`"}
	for _, g := range p.Groups {
		tags = append(tags, "`owner: "+g+"`")
	}
	if len(tags) == 1 {
		return tags[0]
	}
	return strings.Join(tags[:len(tags)-1], ", ") + ", or " + tags[len(tags)-1]
}

func describePlatforms(cfg core.Config) []string {
	var out []string
	for _, p := range cfg.Platforms {
		d := fmt.Sprintf("`%s/` (%s", p.Name, p.Stack)
		if len(p.Groups) > 0 {
			d += ", " + strings.Join(p.Groups, ", ")
		}
		out = append(out, d+")")
	}
	return out
}

func render(tmpl string, data any) (string, error) {
	t, err := template.New("").Parse(tmpl)
	if err != nil {
		return "", err
	}
	var b bytes.Buffer
	err = t.Execute(&b, data)
	return b.String(), err
}

func read(root, rel string) string {
	data, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	return string(data)
}

func write(root, rel, content string) error {
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0o644)
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
