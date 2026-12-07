package scaffold

import (
	"fmt"
	"strings"

	"github.com/dtirer/verity-spec/internal/core"
)

const starterOpenAPI = `openapi: 3.1.0
info:
  title: API
  version: "1"
paths: {}
components:
  schemas: {}
`

const readmeTmpl = `# %s

Product behavior is defined in ` + "`spec/`" + `; every acceptance criterion has an ID, and every platform folder has tests named with the IDs it owns. Start with CLAUDE.md.

` + "```bash" + `
go tool verity conventions            # the spec format
go tool verity init-platform web      # add a platform folder (and its CI job)
go tool verity check                  # lint the spec
go tool verity check web              # web's tests cover what web owns
go tool verity parity                 # criterion × platform matrix
go tool verity sync                   # regenerate CI and CLAUDE.md blocks after upgrading verity
` + "```" + `
`

const rootClaudeTmpl = `# CLAUDE.md

Project-wide rules for agents. Each platform folder has its own CLAUDE.md on top of this.

## Where things are

- ` + "`spec/`" + ` is the source of truth for product behavior: ` + "`features/`, `components/`, `api/` (with `openapi.yaml`)" + `. No platform's code is.
- The spec format is defined by verity. Run ` + "`go tool verity conventions`" + ` and read it before writing or changing a spec page.
- ` + "`verity.json`" + ` lists the platforms. {{if .Platforms}}Now: {{range $i, $p := .Platforms}}{{if $i}}, {{end}}{{$p}}{{end}}.{{else}}None yet: add one with ` + "`go tool verity init-platform <name>`" + `.{{end}}

## Rules

- Read the feature page and every linked page, recursively, before writing code.
- Review the spec before building: list contradictions, gaps and questions, and stop for answers.
- Never decide an ambiguous behavior in code. Propose a criterion (or add the question to the page's ` + "`## Notes`" + `) and wait for approval. Answers go into the spec, so every platform inherits them.
- Criterion IDs are never renumbered or reused. Retire one with ` + "`status: removed`" + ` (and ` + "`replaced_by:`" + ` if a new criterion takes its place).
- Criteria go only in ` + "`## Acceptance criteria`" + ` and ` + "`## Flow: ...`" + ` sections.
- One test per criterion minimum, named with its ID (` + "`test('QP-3: ...')`, `TestQP3_...`, `test_QP3_...`" + `), one ID per test, at the level the criterion's ` + "`level:`" + ` asks for.
- Build in order: API and backend, then components, then features.
- Backend changes stay compatible with client versions still in use.
- When a component changes, check every feature in its "Used by" list and report questions per consumer.
- After adding a criterion, run ` + "`go tool verity pending add <ID>`" + ` so platforms that don't implement it yet aren't blocked. The pending list in ` + "`verity.json`" + ` can only shrink.
- After editing spec pages, run ` + "`go tool verity used-by --write`" + ` and ` + "`go tool verity check --strict`" + `.
- Run ` + "`go tool verity check <platform>`" + ` before calling any task done. A spec change and its implementations can land in one commit.
- Add a platform with ` + "`go tool verity init-platform <name>`" + `. Don't edit ` + "`.github/workflows/verity.yml`" + ` or the generated blocks of CLAUDE.md files; change ` + "`verity.json`" + ` and run ` + "`go tool verity sync`" + `.

## Reviewing a spec page

Prompt: "Read this page and every page it links to. List contradictions, missing cases, and questions." Build nothing. Write the answers into the spec as criteria.

## Reviewing tests

For a criterion and its test, describe a broken implementation that would still pass. If there is one, the test is hollow: rewrite it.
`

const rootClaudeTail = `
## Project notes

Hand-written. ` + "`verity sync`" + ` never changes anything outside the generated block above.
`

const platformClaudeTmpl = `# CLAUDE.md ({{.Name}})

- The spec is in ../spec. Conventions are in the root CLAUDE.md.
- This folder owns criteria tagged {{.OwnerTags}}.
- Where a criterion has a ` + "`{{.Name}}:`" + ` note, follow it.
- Before building a feature, read its page and follow every [[link]].
- Every criterion this folder owns must have a test whose name starts with its ID.
- Criteria listed under ` + "`pending.{{.Name}}`" + ` in verity.json are not built here yet. After adding a test for one, run ` + "`go tool verity pending prune`" + `.
- Generate API types from ../spec/api/openapi.yaml; don't hand-write them.
- If the spec is ambiguous, stop and ask. Answers go into the spec, not only into code.
- Run ` + "`go tool verity check {{.Name}}`" + ` before calling a task done.
- CI: {{.CI}}
`

const platformClaudeTail = `
## Platform notes

Hand-written. ` + "`verity sync`" + ` never changes anything outside the generated block above.
`

// goSetup installs Go and restores the Go build and module caches, keyed by what the job
// compiles. Jobs that only build verity (lint, parity, platforms that aren't Go) share the
// "verity" key, so each restores a complete cache. A Go platform also compiles its own code, so
// it gets a key of its own that adds its go.mod and go.sum. hashFiles skips files that don't
// exist, so the key follows the dependencies whether the platform has its own module or is
// part of the root one, and adding a go.mod later changes it without regenerating anything.
// When the key changes, restore-keys starts from the previous entry and the job saves a new one.
func goSetup(name string, files ...string) string {
	hashed := []string{"'go.mod'", "'go.sum'"}
	for _, f := range files {
		hashed = append(hashed, "'"+f+"'")
	}
	return fmt.Sprintf(`      - uses: actions/setup-go@v7
        with: { go-version-file: go.mod, cache: false } # cached by the next step instead
      - uses: actions/cache@v6
        with:
          path: |
            ~/.cache/go-build
            ~/go/pkg/mod
          key: go-%[1]s-${{ runner.os }}-${{ hashFiles(%[2]s) }}
          restore-keys: go-%[1]s-${{ runner.os }}-
`, name, strings.Join(hashed, ", "))
}

// platformGoSetup is goSetup for a platform job.
func platformGoSetup(p core.Platform) string {
	if p.Stack != "go" {
		return goSetup("verity")
	}
	return goSetup(p.Name, p.Name+"/go.mod", p.Name+"/go.sum")
}

// stackRun is how CI runs one platform's tests.
type stackRun struct {
	runner  string
	setup   []string // extra steps, YAML lines indented for a step list
	test    string   // shell, run in the platform folder; failures are reported by verity check
	results string   // relative to the project root
}

func runFor(p core.Platform) stackRun {
	n := p.Name
	r := stackRun{runner: "ubuntu-latest"}
	switch p.Stack {
	case "go":
		r.test = fmt.Sprintf("mkdir -p ../verity-results\ngo test -json ./... > ../verity-results/%s.json || true", n)
		r.results = fmt.Sprintf("verity-results/%s.json", n)
	case "node":
		r.setup = []string{"- uses: actions/setup-node@v7", "  with: { node-version: 22 }"}
		r.test = fmt.Sprintf("mkdir -p ../verity-results\nif [ -f package-lock.json ]; then npm ci; else npm install; fi\n"+
			"# package.json's test:ci must write JUnit XML to ../verity-results/%s.xml\nnpm run test:ci || true", n)
		r.results = fmt.Sprintf("verity-results/%s.xml", n)
	case "gradle":
		r.setup = []string{"- uses: actions/setup-java@v6", "  with: { distribution: temurin, java-version: 17 }"}
		r.test = fmt.Sprintf("./gradlew test || true\nmkdir -p ../verity-results/%s\n"+
			"find . -path '*/build/test-results/*' -name '*.xml' -exec cp {} ../verity-results/%s/ \\;", n, n)
		r.results = fmt.Sprintf("verity-results/%s", n)
	case "xcode":
		scheme := p.Scheme
		if scheme == "" {
			scheme = "App"
		}
		r.runner = "macos-latest"
		r.setup = []string{"- run: brew install xcresultparser"}
		r.test = fmt.Sprintf("mkdir -p ../verity-results\n"+
			"xcodebuild test -scheme %q -destination 'platform=iOS Simulator,name=iPhone 16' -resultBundlePath ../verity-results/%s.xcresult || true\n"+
			"xcresultparser -o junit ../verity-results/%s.xcresult > ../verity-results/%s.xml || true", scheme, n, n, n)
		r.results = fmt.Sprintf("verity-results/%s.xml", n)
	}
	if p.Test != "" {
		r.test = "mkdir -p ../verity-results\n" + p.Test + " || true"
	}
	if p.Results != "" {
		r.results = p.Results
	}
	return r
}

func ciLine(p core.Platform) string {
	r := runFor(p)
	switch {
	case p.Test != "":
		return fmt.Sprintf("runs `%s` here and reads `%s`. Change both in verity.json.", p.Test, r.results)
	case p.Stack == "go":
		return "runs `go test -json ./...` here."
	case p.Stack == "node":
		return fmt.Sprintf("runs `npm run test:ci` here; it must write JUnit XML to `../verity-results/%s.xml`.", p.Name)
	case p.Stack == "gradle":
		return "runs `./gradlew test` here and reads the JUnit XML in `build/test-results`."
	case p.Stack == "xcode":
		return "runs `xcodebuild test` here (scheme from verity.json, default App) and converts the result bundle with xcresultparser."
	}
	return fmt.Sprintf("reads `%s`.", r.results)
}

func indent(s, prefix string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = prefix + l
	}
	return strings.Join(lines, "\n")
}

// Workflow renders .github/workflows/verity.yml for the configured platforms.
func Workflow(cfg core.Config) string {
	var b strings.Builder
	b.WriteString(`# Generated by ` + "`verity sync`" + ` from verity.json. Don't edit: changes are overwritten.
# To change how a platform's tests run, set "test" and "results" for it in verity.json.
name: verity

on:
  pull_request:
  push:
    branches: [main]

jobs:
  lint:
    name: lint spec
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
        with:
          fetch-depth: 0 # --against needs the base branch
` + goSetup("verity") + `      - name: generated files are current
        run: go tool verity sync --check
      - name: verity check (IDs never deleted or reused vs. base branch)
        env:
          BASE_REF: ${{ github.base_ref }}
        run: |
          if [ -n "$BASE_REF" ]; then
            go tool verity check --strict --against "origin/$BASE_REF"
          else
            go tool verity check --strict
          fi
`)
	for _, p := range cfg.Platforms {
		r := runFor(p)
		fmt.Fprintf(&b, `
  %s:
    runs-on: %s
    steps:
      - uses: actions/checkout@v7
%s`, p.Name, r.runner, platformGoSetup(p))
		for _, l := range r.setup {
			b.WriteString("      " + l + "\n")
		}
		fmt.Fprintf(&b, `      - name: tests
        working-directory: %s
        run: |
%s
      - name: verity check %s
        run: go tool verity check %s --results %s --json verity-results/%s.report.json
      - uses: actions/upload-artifact@v7
        if: always()
        with: { name: verity-results-%s, path: verity-results/, if-no-files-found: ignore }
`, p.Name, indent(r.test, "          "), p.Name, p.Name, r.results, p.Name, p.Name)
	}

	needs := []string{"lint"}
	needs = append(needs, cfg.Names()...)
	fmt.Fprintf(&b, `
  parity:
    needs: [%s]
    if: always()
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
%s      - uses: actions/download-artifact@v8
        with: { pattern: verity-results-*, path: verity-results, merge-multiple: true }
        continue-on-error: true # no results yet
      - name: parity matrix
        run: |
          args=()
`, strings.Join(needs, ", "), goSetup("verity"))
	for _, p := range cfg.Platforms {
		r := runFor(p)
		fmt.Fprintf(&b, "          if [ -e %s ]; then args+=(--results %s=%s); fi\n", r.results, p.Name, r.results)
	}
	b.WriteString(`          go tool verity parity "${args[@]}" | tee -a "$GITHUB_STEP_SUMMARY"
`)
	return b.String()
}
