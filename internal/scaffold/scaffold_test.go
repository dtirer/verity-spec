package scaffold

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dtirer/verity-spec/internal/core"
)

func readFile(t *testing.T, root, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func newProject(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "shop")
	if _, err := Init(dir, InitOptions{LocalTool: "./tools/verity"}); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestInitCreatesSkeleton(t *testing.T) {
	dir := newProject(t)
	for _, rel := range []string{"spec/features/.gitkeep", "spec/components/.gitkeep", "spec/api/openapi.yaml",
		"verity.json", "go.mod", "CLAUDE.md", ".gitignore", "README.md", WorkflowPath} {
		if _, err := os.Stat(filepath.Join(dir, rel)); err != nil {
			t.Errorf("missing %s", rel)
		}
	}
	cfg, err := core.LoadConfig(dir)
	if err != nil || len(cfg.Platforms) != 0 {
		t.Fatalf("config %+v, %v: want no platforms", cfg, err)
	}
	gomod := readFile(t, dir, "go.mod")
	for _, want := range []string{"module shop\n", "\ngo 1.26\n", "tool github.com/dtirer/verity-spec/cmd/verity",
		"replace github.com/dtirer/verity-spec => ./tools/verity"} {
		if !strings.Contains(gomod, want) {
			t.Errorf("go.mod lacks %q:\n%s", want, gomod)
		}
	}
	if !strings.Contains(readFile(t, dir, "CLAUDE.md"), "None yet: add one with `go tool verity init-platform <name>`") {
		t.Error("root CLAUDE.md should say there are no platforms yet")
	}
	if _, err := Init(dir, InitOptions{LocalTool: "./tools/verity"}); err == nil || !strings.Contains(err.Error(), "not empty") {
		t.Fatalf("second init: %v", err)
	}
}

func TestInitWithVersionPinsIt(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "shop")
	if _, err := Init(dir, InitOptions{Version: "v0.3.0"}); err != nil {
		t.Fatal(err)
	}
	gomod := readFile(t, dir, "go.mod")
	for _, want := range []string{"tool github.com/dtirer/verity-spec/cmd/verity\n", "require github.com/dtirer/verity-spec v0.3.0\n"} {
		if !strings.Contains(gomod, want) {
			t.Errorf("go.mod lacks %q:\n%s", want, gomod)
		}
	}
	if strings.Contains(gomod, "replace") {
		t.Errorf("a release needs no replace:\n%s", gomod)
	}
}

func TestInitPlatformDefaultsAndOwnerTags(t *testing.T) {
	dir := newProject(t)
	for _, name := range []string{"backend", "web", "android", "ios"} {
		if _, _, _, err := InitPlatform(dir, name, PlatformOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	yes := true
	if _, _, _, err := InitPlatform(dir, "worker", PlatformOptions{Stack: "custom", Server: &yes}); err == nil ||
		!strings.Contains(err.Error(), "needs 'test' and 'results'") {
		t.Fatalf("custom without test: %v", err)
	}
	if _, _, _, err := InitPlatform(dir, "kiosk", PlatformOptions{}); err == nil || !strings.Contains(err.Error(), "pass --stack") {
		t.Fatalf("no default stack: %v", err)
	}
	if _, _, _, err := InitPlatform(dir, "web", PlatformOptions{}); err == nil || !strings.Contains(err.Error(), "already a platform") {
		t.Fatalf("duplicate: %v", err)
	}

	cfg, _ := core.LoadConfig(dir)
	if !slices.Equal(cfg.Names(), []string{"backend", "web", "android", "ios"}) {
		t.Fatalf("platforms %v", cfg.Names())
	}
	stacks := map[string]string{}
	for _, p := range cfg.Platforms {
		stacks[p.Name] = p.Stack
	}
	if stacks["backend"] != "go" || stacks["web"] != "node" || stacks["android"] != "gradle" || stacks["ios"] != "xcode" {
		t.Fatalf("stacks %v", stacks)
	}
	if !slices.Equal(cfg.Expand(core.ClientsGroup), []string{"web", "android", "ios"}) {
		t.Fatalf("clients = %v", cfg.Expand(core.ClientsGroup))
	}
	if got := readFile(t, dir, "backend/CLAUDE.md"); !strings.Contains(got, "owns criteria tagged `owner: backend`.") {
		t.Errorf("backend CLAUDE.md:\n%s", got)
	}
	if got := readFile(t, dir, "android/CLAUDE.md"); !strings.Contains(got, "owns criteria tagged `owner: android`, or `owner: clients`.") ||
		!strings.Contains(got, "go tool verity check android") {
		t.Errorf("android CLAUDE.md:\n%s", got)
	}
	if got := readFile(t, dir, "CLAUDE.md"); !strings.Contains(got, "`backend/` (go), `web/` (node, clients)") {
		t.Errorf("root CLAUDE.md platforms line:\n%s", got)
	}
}

func TestSyncKeepsHandWrittenTextAndRestoresGeneratedBlock(t *testing.T) {
	dir := newProject(t)
	if _, _, _, err := InitPlatform(dir, "web", PlatformOptions{}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "web", "CLAUDE.md")
	orig := readFile(t, dir, "web/CLAUDE.md")
	edited := strings.Replace(orig, "Run `go tool verity check web`", "Run whatever", 1) + "\nUse pnpm, not npm.\n"
	_ = os.WriteFile(path, []byte(edited), 0o644)
	_ = os.WriteFile(filepath.Join(dir, WorkflowPath), []byte("hand edited\n"), 0o644)

	stale, err := Sync(dir, true)
	if err != nil || !slices.Equal(stale, []string{WorkflowPath, "web/CLAUDE.md"}) {
		t.Fatalf("check: %v %v", stale, err)
	}
	if readFile(t, dir, "web/CLAUDE.md") != edited {
		t.Fatal("--check must not write")
	}
	if _, err := Sync(dir, false); err != nil {
		t.Fatal(err)
	}
	got := readFile(t, dir, "web/CLAUDE.md")
	if !strings.Contains(got, "Run `go tool verity check web`") || !strings.HasSuffix(got, "Use pnpm, not npm.\n") {
		t.Fatalf("after sync:\n%s", got)
	}
	if stale, _ := Sync(dir, true); len(stale) != 0 {
		t.Fatalf("still stale: %v", stale)
	}
}

func TestSyncAddsBlockToHandWrittenFile(t *testing.T) {
	dir := newProject(t)
	_ = os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte("# Our rules\n\nBe kind.\n"), 0o644)
	if _, err := Sync(dir, false); err != nil {
		t.Fatal(err)
	}
	got := readFile(t, dir, "CLAUDE.md")
	if !strings.HasPrefix(got, blockBegin) || !strings.HasSuffix(got, "# Our rules\n\nBe kind.\n") {
		t.Fatalf("got:\n%s", got)
	}
}

func TestWorkflow(t *testing.T) {
	cfg := core.Config{Platforms: []core.Platform{
		{Name: "backend", Stack: "go"},
		{Name: "web", Stack: "node", Groups: []string{"clients"}},
		{Name: "android", Stack: "gradle", Groups: []string{"clients"}},
		{Name: "ios", Stack: "xcode", Groups: []string{"clients"}, Scheme: "Shop"},
		{Name: "worker", Stack: "custom", Test: "make test", Results: "worker/out/junit.xml"},
	}}
	w := Workflow(cfg)
	for _, want := range []string{
		"run: go tool verity sync --check",
		`go tool verity check --strict --against "origin/$BASE_REF"`,
		"BASE_REF: ${{ github.base_ref }}",
		"go test -json ./... > ../verity-results/backend.json || true",
		"go tool verity check backend --results verity-results/backend.json",
		"npm run test:ci || true",
		"go tool verity check android --results verity-results/android --json",
		"runs-on: macos-latest",
		`xcodebuild test -scheme "Shop"`,
		"make test || true",
		"go tool verity check worker --results worker/out/junit.xml",
		"needs: [lint, backend, web, android, ios, worker]",
		"if [ -e verity-results/web.xml ]; then args+=(--results web=verity-results/web.xml); fi",
	} {
		if !strings.Contains(w, want) {
			t.Errorf("workflow lacks %q", want)
		}
	}
	if strings.Contains(w, "\t") {
		t.Error("tabs in YAML")
	}
	// No actions on the deprecated Node.js 20 runtime.
	for _, stale := range []string{"actions/checkout@v4", "actions/setup-go@v5", "actions/setup-node@v4", "actions/upload-artifact@v4", "actions/download-artifact@v4"} {
		if strings.Contains(w, stale) {
			t.Errorf("workflow still uses %s", stale)
		}
	}
	// The Go caches are keyed by what's compiled: lint, parity and the non-Go platforms (web,
	// android, ios, worker) share the verity key; the Go platform (backend) has its own, which
	// follows its dependency files whether or not they exist yet.
	verityKey := "key: go-verity-${{ runner.os }}-${{ hashFiles('go.mod', 'go.sum') }}"
	backendKey := "key: go-backend-${{ runner.os }}-${{ hashFiles('go.mod', 'go.sum', 'backend/go.mod', 'backend/go.sum') }}"
	if n := strings.Count(w, verityKey); n != 2+4 {
		t.Errorf("verity key used %d times, want 6", n)
	}
	if strings.Count(w, backendKey) != 1 || strings.Count(w, "key: go-") != 7 {
		t.Error("only backend should have a key of its own")
	}
	if strings.Count(w, "cache: false") != 7 || strings.Count(w, "restore-keys: go-") != 7 || strings.Contains(w, "CLAUDE.md\n") {
		t.Error("each setup-go should leave caching to actions/cache, with restore-keys, never keyed on CLAUDE.md")
	}
	if empty := Workflow(core.Config{}); !strings.Contains(empty, "needs: [lint]") {
		t.Error("no platforms: parity should need only lint")
	}
}

func TestInitPlatformMarksOwnedCriteriaPending(t *testing.T) {
	dir := newProject(t)
	_ = os.WriteFile(filepath.Join(dir, "spec/components/picker.md"),
		[]byte("# Picker\nid: PK\n\n## Acceptance criteria\n- PK-1: a\n  owner: clients\n- PK-2: b\n  owner: backend\n- PK-3: c\n  status: removed\n"), 0o644)
	_, pending, _, err := InitPlatform(dir, "android", PlatformOptions{})
	if err != nil || !slices.Equal(pending, []string{"PK-1"}) {
		t.Fatalf("pending %v, err %v", pending, err)
	}
	cfg, _ := core.LoadConfig(dir)
	if !slices.Equal(cfg.Pending["android"], []string{"PK-1"}) {
		t.Fatalf("verity.json pending %v", cfg.Pending)
	}
	if _, pending, _, _ := InitPlatform(dir, "backend", PlatformOptions{}); !slices.Equal(pending, []string{"PK-2"}) {
		t.Fatalf("backend pending %v", pending)
	}
}
