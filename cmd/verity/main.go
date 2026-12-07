// Command spec checks that each platform's tests cover the spec criteria it owns.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"

	verity "github.com/dtirer/verity-spec"
	"github.com/dtirer/verity-spec/internal/core"
	"github.com/dtirer/verity-spec/internal/scaffold"
)

const usage = `verity: linked-spec tooling

Usage:
  verity init <dir> [flags]             create a project: spec/, verity.json, go.mod, CLAUDE.md, CI workflow
  verity init-platform <name> [flags]   add a platform folder, its CLAUDE.md and its CI job
  verity check [platform] [flags]       lint the spec; with a platform, check its tests cover what it owns
  verity parity [flags]                 criterion × platform table for every platform
  verity used-by [--write]              derive each component's "Used by" list from links
  verity sync [--check]                 regenerate the CI workflow and generated CLAUDE.md blocks
  verity pending [add|remove|prune]     criteria a platform may be missing for now (verity.json)
  verity conventions                    print CONVENTIONS.md (the spec format)
  verity version

In a project, run it as: go tool verity <command>

Common flags:
  --root DIR      project root (default: nearest folder above the current one with verity.json)

Run 'verity <command> -h' for a command's flags.
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

type stringList []string

func (s *stringList) String() string     { return strings.Join(*s, ",") }
func (s *stringList) Set(v string) error { *s = append(*s, v); return nil }

// parseInterleaved lets flags come before or after the positional argument.
func parseInterleaved(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			return pos, nil
		}
		pos = append(pos, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	switch args[0] {
	case "check":
		return cmdCheck(args[1:], stdout, stderr)
	case "parity":
		return cmdParity(args[1:], stdout, stderr)
	case "used-by":
		return cmdUsedBy(args[1:], stdout, stderr)
	case "init":
		return cmdInit(args[1:], stdout, stderr)
	case "init-platform":
		return cmdInitPlatform(args[1:], stdout, stderr)
	case "sync":
		return cmdSync(args[1:], stdout, stderr)
	case "pending":
		return cmdPending(args[1:], stdout, stderr)
	case "conventions":
		fmt.Fprint(stdout, verity.Conventions)
		return 0
	case "version", "--version", "-v":
		fmt.Fprintln(stdout, version())
		return 0
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	}
	fmt.Fprintf(stderr, "verity: unknown command %q\n\n%s", args[0], usage)
	return 2
}

// version is verity's module version, or "dev" for a source build. Installed with
// `go install ...@v0.1.0`, verity is the main module. Run as `go tool verity` in a project,
// the project is the main module and verity is one of its dependencies.
var version = func() string {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return "dev"
	}
	return moduleVersion(bi)
}

func moduleVersion(bi *debug.BuildInfo) string {
	m := &bi.Main
	if m.Path != scaffold.ToolModule {
		m = nil
		for _, d := range bi.Deps {
			if d.Path == scaffold.ToolModule {
				m = d
			}
		}
	}
	// A replace (a local checkout) or a pseudo-version for an untagged build has no release to pin.
	if m == nil || m.Replace != nil || m.Version == "" || m.Version == "(devel)" || strings.HasPrefix(m.Version, "v0.0.0-") {
		return "dev"
	}
	return m.Version
}

// goGetTool pins verity in a new project: it writes go.sum, so `go tool verity` works at once.
// A variable so tests don't need the network.
var goGetTool = func(dir, version string) error {
	cmd := exec.Command("go", "get", "-tool", scaffold.ToolModule+"/cmd/verity@"+version)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func loadSpec(root string, iss *core.Issues) (*core.Spec, error) {
	if root == "" {
		r, err := core.FindRoot(".")
		if err != nil {
			return nil, err
		}
		root = r
	}
	root, _ = filepath.Abs(root)
	return core.Load(root, iss)
}

func printIssues(w io.Writer, iss *core.Issues) {
	for _, m := range iss.Warnings {
		fmt.Fprintf(w, "warning: %s\n", m)
	}
	for _, m := range iss.Errors {
		fmt.Fprintf(w, "error: %s\n", m)
	}
}

func cmdCheck(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("verity check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", "", "project root")
	var results stringList
	fs.Var(&results, "results", "test results file (JUnit XML or `go test -json`); repeatable")
	jsonOut := fs.String("json", "", "write the report as JSON to this file")
	strict := fs.Bool("strict", false, "treat warnings about the spec itself (stale Used by) as errors")
	against := fs.String("against", "", "git ref of an earlier spec; fail if criterion IDs were deleted or reused")
	quiet := fs.Bool("q", false, "only print problems")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: verity check [platform] [flags]\n\nWithout a platform, only lints the spec. Flags:")
		fs.PrintDefaults()
	}
	pos, err := parseInterleaved(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) > 1 {
		fs.Usage()
		return 2
	}

	iss := &core.Issues{}
	s, err := loadSpec(*root, iss)
	if err != nil {
		fmt.Fprintf(stderr, "verity check: %v\n", err)
		return 2
	}
	core.Lint(s, iss, *strict)
	if *against != "" {
		core.CheckAgainst(s, *against, iss)
	}

	var rep *core.Report
	if len(pos) == 1 {
		rep, err = core.CheckPlatform(s, pos[0], results, iss)
		if err != nil {
			fmt.Fprintf(stderr, "verity check: %v\n", err)
			return 2
		}
		if !*quiet {
			fmt.Fprintf(stdout, "verity check %s  (%s)\n", rep.Platform, s.Root)
			for _, id := range rep.Owned() {
				c := rep.Criteria[id]
				fmt.Fprintf(stdout, "  %-14s %-8s %d test(s)\n", id, c.Status, len(c.Tests))
			}
		}
	}
	if *jsonOut != "" {
		var payload any = struct {
			Platform any `json:"platform"`
			core.Issues
		}{nil, *iss}
		if rep != nil {
			rep.Issues = *iss
			payload = rep
		}
		data, _ := json.MarshalIndent(payload, "", "  ")
		if err := os.WriteFile(*jsonOut, append(data, '\n'), 0o644); err != nil {
			fmt.Fprintf(stderr, "verity check: %v\n", err)
			return 2
		}
	}

	printIssues(stderr, iss)
	var summary string
	if rep != nil {
		owned := rep.Owned()
		good := 0
		for _, id := range owned {
			if c := rep.Criteria[id]; c.Status == "pass" || c.Status == "covered" {
				good++
			}
		}
		word := "covered"
		if rep.ResultsGiven {
			word = "pass"
		}
		pending := 0
		for _, id := range owned {
			if rep.Criteria[id].Status == "pending" {
				pending++
			}
		}
		summary = fmt.Sprintf("%d criteria owned by %s, %d %s", len(owned), rep.Platform, good, word)
		if pending > 0 {
			summary += fmt.Sprintf(", %d pending", pending)
		}
	} else {
		active := 0
		for _, c := range s.Criteria {
			if !c.Removed() {
				active++
			}
		}
		summary = fmt.Sprintf("%d pages, %d active criteria", len(s.Pages), active)
	}
	if len(iss.Errors) > 0 {
		fmt.Fprintf(stdout, "FAIL: %s, %d error(s)\n", summary, len(iss.Errors))
		return 1
	}
	fmt.Fprintf(stdout, "OK: %s\n", summary)
	return 0
}

func cmdParity(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("verity parity", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", "", "project root")
	platformsFlag := fs.String("platforms", "", "comma-separated columns (default: every platform in verity.json; missing folders show 'no folder')")
	var results stringList
	fs.Var(&results, "results", "platform=FILE test results for that platform (JUnit XML or `go test -json`); repeatable")
	format := fs.String("format", "md", "md or json")
	failOnGaps := fs.Bool("fail-on-gaps", false, "exit 1 if any existing platform folder has a missing, failing or not-run criterion")
	if _, err := parseInterleaved(fs, args); err != nil {
		return 2
	}
	iss := &core.Issues{}
	s, err := loadSpec(*root, iss)
	if err != nil {
		fmt.Fprintf(stderr, "verity parity: %v\n", err)
		return 2
	}
	core.Lint(s, iss, false)

	platforms := s.Config.Names()
	if *platformsFlag != "" {
		platforms = strings.Split(*platformsFlag, ",")
	}
	byPlatform := map[string][]string{}
	for _, r := range results {
		pl, file, ok := strings.Cut(r, "=")
		if !ok || !slices.Contains(platforms, pl) {
			fmt.Fprintf(stderr, "verity parity: --results wants platform=FILE with a known platform, got %q\n", r)
			return 2
		}
		byPlatform[pl] = append(byPlatform[pl], file)
	}

	reports := map[string]*core.Report{}
	for _, pl := range platforms {
		if st, err := os.Stat(filepath.Join(s.Root, pl)); err != nil || !st.IsDir() {
			continue
		}
		rep, err := core.CheckPlatform(s, pl, byPlatform[pl], &core.Issues{})
		if err != nil {
			fmt.Fprintf(stderr, "verity parity: %v\n", err)
			return 2
		}
		reports[pl] = rep
	}
	p := core.BuildParity(s, platforms, reports)
	if *format == "json" {
		data, _ := json.MarshalIndent(p, "", "  ")
		fmt.Fprintln(stdout, string(data))
	} else {
		fmt.Fprint(stdout, p.Markdown())
	}
	printIssues(stderr, iss)
	if *failOnGaps {
		for _, pl := range platforms {
			if sum := p.Summary[pl]; sum.Folder && sum.Gaps > 0 {
				return 1
			}
		}
	}
	return 0
}

func cmdUsedBy(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("verity used-by", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", "", "project root")
	write := fs.Bool("write", false, "rewrite stale '## Used by' sections in place")
	if _, err := parseInterleaved(fs, args); err != nil {
		return 2
	}
	iss := &core.Issues{}
	s, err := loadSpec(*root, iss)
	if err != nil {
		fmt.Fprintf(stderr, "verity used-by: %v\n", err)
		return 2
	}
	if *write {
		changed, err := core.WriteUsedBy(s)
		if err != nil {
			fmt.Fprintf(stderr, "verity used-by: %v\n", err)
			return 2
		}
		for _, p := range changed {
			fmt.Fprintf(stdout, "updated %s\n", p)
		}
		if len(changed) == 0 {
			fmt.Fprintln(stdout, "all 'Used by' sections are current")
		}
		return 0
	}
	derived := core.DeriveUsedBy(s)
	for _, p := range s.Pages {
		lines, ok := derived[p.Path]
		if !ok {
			continue
		}
		fmt.Fprintf(stdout, "%s (%s)\n", p.Title, p.Path)
		if len(lines) == 0 {
			fmt.Fprintln(stdout, "  (not used)")
		}
		for _, l := range lines {
			fmt.Fprintf(stdout, "  %s\n", l)
		}
	}
	return 0
}

func findRoot(root string) (string, error) {
	if root != "" {
		return filepath.Abs(root)
	}
	return core.FindRoot(".")
}

func cmdInit(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("verity init", flag.ContinueOnError)
	fs.SetOutput(stderr)
	module := fs.String("module", "", "Go module name for the root go.mod (default: the folder name)")
	local := fs.String("local-tool", "", "path, relative to the project, to a verity-spec checkout (e.g. ../verity-spec); pins the tool with a replace, for working on verity")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: verity init <dir> [flags]\n\nFlags:")
		fs.PrintDefaults()
	}
	pos, err := parseInterleaved(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) != 1 {
		fs.Usage()
		return 2
	}
	v := version()
	if v == "dev" {
		v = ""
	}
	if *local == "" && v == "" {
		fmt.Fprintln(stderr, "verity init: this is a source build of verity, with no version to pin. Install a release "+
			"(go install "+scaffold.ToolModule+"/cmd/verity@latest), or pass --local-tool <path to a verity-spec checkout>.")
		return 2
	}
	created, err := scaffold.Init(pos[0], scaffold.InitOptions{Module: *module, LocalTool: *local, Version: v})
	for _, f := range created {
		fmt.Fprintf(stdout, "created %s\n", filepath.Join(pos[0], f))
	}
	if err != nil {
		fmt.Fprintf(stderr, "verity init: %v\n", err)
		return 1
	}
	pinned := false
	if *local == "" {
		if err := goGetTool(pos[0], v); err != nil {
			fmt.Fprintf(stderr, "verity init: couldn't download verity %s to fill in go.sum: %v\n", v, err)
		} else {
			pinned = true
			fmt.Fprintf(stdout, "pinned verity %s in %s\n", v, filepath.Join(pos[0], "go.mod"))
		}
	}
	fmt.Fprintln(stdout, "\nNext:")
	fmt.Fprintf(stdout, "  cd %s\n", pos[0])
	switch {
	case *local != "":
		fmt.Fprintf(stdout, "  copy verity's source into %s\n", *local)
	case !pinned:
		fmt.Fprintf(stdout, "  go get -tool %s/cmd/verity@%s\n", scaffold.ToolModule, v)
	}
	fmt.Fprintln(stdout, "  go tool verity init-platform backend   (and web, android, ios...)")
	return 0
}

func cmdInitPlatform(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("verity init-platform", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", "", "project root")
	stack := fs.String("stack", "", "how CI runs its tests: "+strings.Join(core.Stacks, ", ")+" (default from the name)")
	server := fs.Bool("server", false, "not a client: don't add it to the clients group (default for backend)")
	client := fs.Bool("client", false, "a client: add it to the clients group (default for anything but backend)")
	var groups stringList
	fs.Var(&groups, "group", "also add it to this owner group, e.g. mobile; repeatable")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: verity init-platform <name> [flags]\n\nFlags:")
		fs.PrintDefaults()
	}
	pos, err := parseInterleaved(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) != 1 || (*server && *client) {
		fs.Usage()
		return 2
	}
	r, err := findRoot(*root)
	if err != nil {
		fmt.Fprintf(stderr, "verity init-platform: %v\n", err)
		return 2
	}
	opt := scaffold.PlatformOptions{Stack: *stack, Groups: groups}
	if *server || *client {
		isServer := *server
		opt.Server = &isServer
	}
	p, pending, changed, err := scaffold.InitPlatform(r, pos[0], opt)
	if err != nil {
		fmt.Fprintf(stderr, "verity init-platform: %v\n", err)
		return 2
	}
	defer func() {
		if len(pending) > 0 {
			fmt.Fprintf(stdout, "%d criteria it owns are pending: CI reports them but doesn't fail until they get tests.\n", len(pending))
		}
	}()
	owners := "owner: " + p.Name
	for _, g := range p.Groups {
		owners += ", owner: " + g
	}
	fmt.Fprintf(stdout, "added platform %s (stack %s; owns criteria tagged %s)\n", p.Name, p.Stack, owners)
	for _, f := range changed {
		fmt.Fprintf(stdout, "  wrote %s\n", f)
	}
	return 0
}

func cmdSync(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("verity sync", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", "", "project root")
	check := fs.Bool("check", false, "write nothing; exit 1 if any generated file is out of date")
	if _, err := parseInterleaved(fs, args); err != nil {
		return 2
	}
	r, err := findRoot(*root)
	if err != nil {
		fmt.Fprintf(stderr, "verity sync: %v\n", err)
		return 2
	}
	changed, err := scaffold.Sync(r, *check)
	if err != nil {
		fmt.Fprintf(stderr, "verity sync: %v\n", err)
		return 2
	}
	switch {
	case len(changed) == 0:
		fmt.Fprintln(stdout, "generated files are current")
	case *check:
		for _, f := range changed {
			fmt.Fprintf(stderr, "out of date: %s\n", f)
		}
		fmt.Fprintln(stderr, "run `go tool verity sync` and commit the result")
		return 1
	default:
		for _, f := range changed {
			fmt.Fprintf(stdout, "updated %s\n", f)
		}
	}
	return 0
}

func cmdPending(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("verity pending", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", "", "project root")
	platformsFlag := fs.String("platforms", "", "comma-separated platforms (add: default every owner without a test; remove: default all)")
	fs.Usage = func() {
		fmt.Fprint(stderr, `Usage:
  verity pending                              list pending criteria per platform
  verity pending add <ID>... [--platforms a,b]  allow platforms to be missing these for now
  verity pending remove <ID>... [--platforms a,b]
  verity pending prune                        drop entries that now have tests, or no longer apply

Flags:
`)
		fs.PrintDefaults()
	}
	pos, err := parseInterleaved(fs, args)
	if err != nil {
		return 2
	}
	r, err := findRoot(*root)
	if err != nil {
		fmt.Fprintf(stderr, "verity pending: %v\n", err)
		return 2
	}
	s, err := core.Load(r, &core.Issues{})
	if err != nil {
		fmt.Fprintf(stderr, "verity pending: %v\n", err)
		return 2
	}
	var platforms []string
	if *platformsFlag != "" {
		platforms = strings.Split(*platformsFlag, ",")
	}
	sub := "list"
	if len(pos) > 0 {
		sub, pos = pos[0], pos[1:]
	}
	report := func(verb string, m map[string][]string) {
		if len(m) == 0 {
			fmt.Fprintf(stdout, "nothing %s\n", verb)
		}
		for _, p := range s.Config.Names() {
			if ids := m[p]; len(ids) > 0 {
				fmt.Fprintf(stdout, "%s %s: %s\n", verb, p, strings.Join(ids, ", "))
			}
		}
	}
	switch sub {
	case "list":
		if len(s.Config.Pending) == 0 {
			fmt.Fprintln(stdout, "nothing pending")
		}
		for _, p := range s.Config.Names() {
			if ids := s.Config.Pending[p]; len(ids) > 0 {
				fmt.Fprintf(stdout, "%s: %s\n", p, strings.Join(ids, ", "))
			}
		}
		return 0
	case "add":
		if len(pos) == 0 {
			fs.Usage()
			return 2
		}
		added, err := core.PendingAdd(s, pos, platforms)
		if err != nil {
			fmt.Fprintf(stderr, "verity pending add: %v\n", err)
			return 2
		}
		report("added to pending for", added)
	case "remove":
		if len(pos) == 0 {
			fs.Usage()
			return 2
		}
		report("removed from pending for", core.PendingRemove(s, pos, platforms))
	case "prune":
		report("pruned from", core.PendingPrune(s))
	default:
		fs.Usage()
		return 2
	}
	if err := s.Config.Save(r); err != nil {
		fmt.Fprintf(stderr, "verity pending: %v\n", err)
		return 2
	}
	return 0
}
