package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func project(t *testing.T) string {
	root := t.TempDir()
	files := map[string]string{
		"verity.json":               `{"platforms": [{"name": "web", "stack": "node", "groups": ["clients"]}, {"name": "ios", "stack": "xcode", "groups": ["clients"]}]}`,
		"spec/components/picker.md": "# Picker\nid: PK\n\n## Acceptance criteria\n- PK-1: Never below min\n  owner: clients\n\n## Used by\n\n- [[Basket]] BSK-1\n",
		"spec/features/basket.md":   "# Basket\nid: BSK\n\n## Flow: Add\n- BSK-1: Uses [[Picker]]\n  owner: clients\n",
		"web/a.test.ts":             "test('PK-1: a', () => {});\n",
	}
	for rel, text := range files {
		p := filepath.Join(root, rel)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func call(args ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	code := run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestCheckExitCodesAndFlagOrder(t *testing.T) {
	root := project(t)
	if code, out, errOut := call("check", "--root", root, "--strict"); code != 0 {
		t.Fatalf("lint: %d\n%s%s", code, out, errOut)
	}
	jsonPath := filepath.Join(t.TempDir(), "r.json")
	// flags after the positional platform still parse
	code, out, errOut := call("check", "web", "--root", root, "--json", jsonPath)
	if code != 1 || !strings.Contains(errOut, "missing test: BSK-1") || !strings.Contains(out, "FAIL") {
		t.Fatalf("code=%d\n%s%s", code, out, errOut)
	}
	var rep struct {
		Platform string
		Errors   []string
	}
	data, _ := os.ReadFile(jsonPath)
	if err := json.Unmarshal(data, &rep); err != nil || rep.Platform != "web" || len(rep.Errors) != 1 {
		t.Fatalf("json: %v %s", err, data)
	}
	if code, _, _ := call("check", "--root", root, "nowhere"); code != 2 {
		t.Fatalf("unknown platform should be a usage error, got %d", code)
	}
}

func TestParityAndUsedBy(t *testing.T) {
	root := project(t)
	code, out, _ := call("parity", "--root", root, "--platforms", "web,ios")
	if code != 0 || !strings.Contains(out, "| **BSK-1** Uses [[Picker]] | ⚠️ missing | – no folder |") {
		t.Fatalf("code=%d\n%s", code, out)
	}
	if code, _, _ := call("parity", "--root", root, "--platforms", "web", "--fail-on-gaps"); code != 1 {
		t.Fatalf("--fail-on-gaps: %d", code)
	}
	if code, out, _ := call("used-by", "--root", root); code != 0 || !strings.Contains(out, "- [[Basket]] BSK-1") {
		t.Fatalf("used-by: %d %s", code, out)
	}
}

func TestConventionsAreEmbedded(t *testing.T) {
	_, out, _ := call("conventions")
	if !strings.HasPrefix(out, "# Spec conventions") {
		t.Fatalf("got %.40q", out)
	}
}

func TestInitThenInitPlatformThenCheck(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "shop")
	if code, _, errOut := call("init", dir); code != 2 || !strings.Contains(errOut, "--local-tool") {
		t.Fatalf("init without a version or --local-tool: %d %s", code, errOut)
	}
	if code, out, errOut := call("init", dir, "--local-tool", "./tools/verity"); code != 0 || !strings.Contains(out, "created") {
		t.Fatalf("init: %d\n%s%s", code, out, errOut)
	}
	code, out, errOut := call("init-platform", "web", "--root", dir)
	if code != 0 || !strings.Contains(out, "added platform web (stack node; owns criteria tagged owner: web, owner: clients)") {
		t.Fatalf("init-platform: %d\n%s%s", code, out, errOut)
	}
	if code, _, errOut := call("init-platform", "--root", dir, "--server", "--client", "x"); code != 2 {
		t.Fatalf("--server with --client should be a usage error: %d %s", code, errOut)
	}
	if code, out, errOut := call("check", "web", "--root", dir); code != 0 {
		t.Fatalf("empty spec, empty web/: %d\n%s%s", code, out, errOut)
	}
	if code, out, _ := call("sync", "--check", "--root", dir); code != 0 || !strings.Contains(out, "current") {
		t.Fatalf("sync --check right after init: %d %s", code, out)
	}
	_ = os.WriteFile(filepath.Join(dir, ".github/workflows/verity.yml"), []byte("x\n"), 0o644)
	if code, _, errOut := call("sync", "--check", "--root", dir); code != 1 || !strings.Contains(errOut, "out of date: .github/workflows/verity.yml") {
		t.Fatalf("sync --check after edit: %d %s", code, errOut)
	}
}

func TestPendingCommand(t *testing.T) {
	root := project(t)
	if code, out, _ := call("pending", "--root", root); code != 0 || !strings.Contains(out, "nothing pending") {
		t.Fatalf("list: %d %s", code, out)
	}
	code, out, errOut := call("pending", "add", "BSK-1", "--root", root)
	if code != 0 || !strings.Contains(out, "added to pending for web: BSK-1") {
		t.Fatalf("add: %d %s %s", code, out, errOut)
	}
	// web's only gap is now pending, so the check passes and says so.
	code, out, errOut = call("check", "web", "--root", root)
	if code != 0 || !strings.Contains(out, "BSK-1          pending") || !strings.Contains(out, "1 pending") {
		t.Fatalf("check: %d\n%s%s", code, out, errOut)
	}
	if code, out, _ := call("parity", "--root", root, "--platforms", "web"); !strings.Contains(out, "⏳ pending") || code != 0 {
		t.Fatalf("parity: %d %s", code, out)
	}
	_ = os.WriteFile(filepath.Join(root, "web", "b.test.ts"), []byte("test('BSK-1: uses picker', () => {});\n"), 0o644)
	if code, _, errOut := call("check", "web", "--root", root); code != 1 || !strings.Contains(errOut, "BSK-1 has a test on web now") {
		t.Fatalf("check after test: %d %s", code, errOut)
	}
	if code, out, _ := call("pending", "prune", "--root", root); code != 0 || !strings.Contains(out, "pruned from web: BSK-1") {
		t.Fatalf("prune: %d %s", code, out)
	}
	if code, _, _ := call("check", "web", "--root", root); code != 0 {
		t.Fatalf("check after prune: %d", code)
	}
	if code, _, errOut := call("pending", "add", "BSK-1", "--platforms", "nowhere", "--root", root); code != 2 || !strings.Contains(errOut, "not a platform") {
		t.Fatalf("bad platform: %d %s", code, errOut)
	}
}
