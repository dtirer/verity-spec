package core

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const component = `# Picker
id: PK

## Acceptance criteria
- PK-1: Value never below min
  owner: clients
- PK-2: Value never above max
  owner: clients
- PK-3: Retired
  status: removed

## Used by

- [[Basket]] BSK-1
`

const feature = `# Basket
id: BSK

## Flow: Add
- BSK-1: Uses [[Picker]] (min 1)
  owner: clients
- BSK-2: Server merges duplicate lines
  owner: backend

## Notes
Free prose.
`

const config = `{
  "platforms": [
    {"name": "backend", "stack": "go"},
    {"name": "web", "stack": "node", "groups": ["clients"]},
    {"name": "ios", "stack": "xcode", "groups": ["clients"]},
    {"name": "android", "stack": "gradle", "groups": ["clients"]}
  ]
}
`

type fixture struct {
	t    *testing.T
	root string
}

func newFixture(t *testing.T) *fixture {
	f := &fixture{t, t.TempDir()}
	f.write("verity.json", config)
	f.write("spec/components/picker.md", component)
	f.write("spec/features/basket.md", feature)
	return f
}

func (f *fixture) write(rel, text string) {
	f.t.Helper()
	p := filepath.Join(f.root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) lint(strict bool) (*Spec, *Issues) {
	f.t.Helper()
	iss := &Issues{}
	s, err := Load(f.root, iss)
	if err != nil {
		f.t.Fatal(err)
	}
	Lint(s, iss, strict)
	return s, iss
}

func (f *fixture) check(platform string, results ...string) (*Report, *Issues) {
	f.t.Helper()
	s, iss := f.lint(false)
	rep, err := CheckPlatform(s, platform, results, iss)
	if err != nil {
		f.t.Fatal(err)
	}
	return rep, iss
}

func (f *fixture) jsTests(platform string, names ...string) {
	var b strings.Builder
	for _, n := range names {
		b.WriteString("test('" + n + "', () => {});\n")
	}
	f.write(platform+"/app.test.ts", b.String())
}

func hasMsg(msgs []string, sub string) bool {
	return slices.ContainsFunc(msgs, func(m string) bool { return strings.Contains(m, sub) })
}

// ---- lint

func TestCleanSpecPasses(t *testing.T) {
	_, iss := newFixture(t).lint(true)
	if len(iss.Errors) > 0 || len(iss.Warnings) > 0 {
		t.Fatalf("want clean, got %+v", iss)
	}
}

func TestCriteriaOnlyFromCriteriaSections(t *testing.T) {
	f := newFixture(t)
	f.write("spec/features/basket.md", feature+`
## Open questions
- BSK-9: does this count?

## Background
- BSK10: neither does this
`)
	f.write("spec/api/x.md", "# Stuff\nid: XX\n\n- XX-1: before any section\n  owner: backend\n\n## Acceptance criteria\n- XX-2: counts\n  owner: backend\n")
	s, iss := f.lint(false)
	for _, id := range []string{"BSK-9", "XX-1"} {
		if s.Criteria[id] != nil {
			t.Errorf("%s parsed outside a criteria section", id)
		}
	}
	if s.Criteria["XX-2"] == nil {
		t.Error("XX-2 in ## Acceptance criteria not parsed")
	}
	for _, want := range []string{"basket.md:14: looks like a criterion", "basket.md:17: looks like a criterion", "x.md:4: looks like a criterion"} {
		if !hasMsg(iss.Warnings, want) {
			t.Errorf("missing warning %q in %v", want, iss.Warnings)
		}
	}
	if len(iss.Errors) > 0 {
		t.Errorf("stray lines should only warn: %v", iss.Errors)
	}
}

func TestPageTypeComesFromFolderNotTitle(t *testing.T) {
	f := newFixture(t)
	f.write("spec/api/cart.md", "# Cart backend\nid: API-CART\n\n## Acceptance criteria\n- API-CART-1: Lists lines\n  owner: backend\n")
	s, iss := f.lint(true)
	if len(iss.Errors) > 0 {
		t.Fatalf("errors: %v", iss.Errors)
	}
	for _, p := range s.Pages {
		if p.Path == "spec/api/cart.md" && p.Kind != "api" {
			t.Fatalf("kind = %s", p.Kind)
		}
	}
}

func TestBrokenLinkFails(t *testing.T) {
	f := newFixture(t)
	f.write("spec/features/basket.md", strings.Replace(feature, "[[Picker]]", "[[Pickr]]", 1))
	_, iss := f.lint(false)
	if !hasMsg(iss.Errors, "[[Pickr]] does not resolve") {
		t.Fatalf("errors: %v", iss.Errors)
	}
}

func TestBadCriteriaFail(t *testing.T) {
	f := newFixture(t)
	f.write("spec/features/basket.md", strings.NewReplacer(
		"- BSK-2: Server merges duplicate lines\n  owner: backend", "- BSK-2: Server merges duplicate lines\n  level: magic\n  colour: red",
		"- BSK-1:", "- PK-7:",
		"owner: clients", "owner: server",
	).Replace(feature))
	_, iss := f.lint(false)
	for _, want := range []string{"BSK-2 has no owner", "level 'magic'",
		"PK-7 does not use this page's prefix", "owner 'server' is not a platform"} {
		if !hasMsg(iss.Errors, want) {
			t.Errorf("missing error %q in %v", want, iss.Errors)
		}
	}
	// An unknown lowercase key may be a note for a platform that isn't added yet.
	if !hasMsg(iss.Warnings, "note for 'colour', which is not a platform") {
		t.Errorf("warnings: %v", iss.Warnings)
	}
}

func TestDuplicateAndMalformedIDs(t *testing.T) {
	f := newFixture(t)
	f.write("spec/features/basket.md", feature+"\n## Flow: More\n- BSK-1: again\n  owner: backend\n- BSK3: bad\n")
	_, iss := f.lint(false)
	if !hasMsg(iss.Errors, "BSK-1 is already defined") || !hasMsg(iss.Errors, "malformed criterion ID") {
		t.Fatalf("errors: %v", iss.Errors)
	}
}

func TestPrefixCollisionOnceHyphensDropped(t *testing.T) {
	f := newFixture(t)
	f.write("spec/api/a.md", "# API: A\nid: API-CART\n")
	f.write("spec/api/b.md", "# API: B\nid: APIC-ART\n")
	_, iss := f.lint(false)
	if !hasMsg(iss.Errors, "collides with") {
		t.Fatalf("errors: %v", iss.Errors)
	}
}

func TestUsedByStaleThenWrite(t *testing.T) {
	f := newFixture(t)
	f.write("spec/components/picker.md", strings.Replace(component, "- [[Basket]] BSK-1\n", "", 1))
	_, iss := f.lint(false)
	if len(iss.Errors) > 0 || !hasMsg(iss.Warnings, "Used by") {
		t.Fatalf("want a stale warning only, got %+v", iss)
	}
	if _, iss = f.lint(true); !hasMsg(iss.Errors, "Used by") {
		t.Fatal("strict should make it an error")
	}
	s, _ := f.lint(false)
	changed, err := WriteUsedBy(s)
	if err != nil || !slices.Equal(changed, []string{"spec/components/picker.md"}) {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	if _, iss = f.lint(true); len(iss.Errors)+len(iss.Warnings) > 0 {
		t.Fatalf("after write: %+v", iss)
	}
}

func TestUsedByAppendedWhenSectionMissing(t *testing.T) {
	f := newFixture(t)
	f.write("spec/components/picker.md", strings.Split(component, "## Used by")[0])
	s, _ := f.lint(false)
	if _, err := WriteUsedBy(s); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(f.root, "spec/components/picker.md"))
	if !strings.HasSuffix(string(data), "## Used by\n\n- [[Basket]] BSK-1\n") {
		t.Fatalf("got:\n%s", data)
	}
}

func TestOpenAPIOperationsMustExist(t *testing.T) {
	f := newFixture(t)
	f.write("spec/api/openapi.yaml", "paths:\n  /items:\n    get:\n      summary: x\n  /other:\n    post: {}\n")
	f.write("spec/api/items.md", "# API: Items\nid: API-ITEMS\nopenapi: GET /items, POST /items\n\n## Acceptance criteria\n- API-ITEMS-1: Lists items\n  owner: backend\n")
	_, iss := f.lint(false)
	if len(iss.Errors) != 1 || !strings.Contains(iss.Errors[0], "'POST /items' is not defined") {
		t.Fatalf("errors: %v", iss.Errors)
	}
}

func TestAgainstDetectsDeletedAndReusedIDs(t *testing.T) {
	f := newFixture(t)
	git := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", f.root}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q")
	git("add", ".")
	git("commit", "-qm", "base")
	f.write("spec/components/picker.md", strings.NewReplacer(
		"- PK-2: Value never above max\n  owner: clients\n", "",
		"- PK-3: Retired\n  status: removed", "- PK-3: Reused number\n  owner: clients",
	).Replace(component))
	s, iss := f.lint(false)
	CheckAgainst(s, "HEAD", iss)
	if !hasMsg(iss.Errors, "PK-2 existed in HEAD") || !hasMsg(iss.Errors, "PK-3 was removed in HEAD") {
		t.Fatalf("errors: %v", iss.Errors)
	}
}

// ---- platform checks

func TestAllCoveredPasses(t *testing.T) {
	f := newFixture(t)
	f.jsTests("web", "PK-1: a", "PK-2: b", "BSK-1: c", "unrelated helper test")
	rep, iss := f.check("web")
	if len(iss.Errors) > 0 {
		t.Fatal(iss.Errors)
	}
	if got := rep.Criteria["PK-1"].Status; got != "covered" {
		t.Fatalf("PK-1 = %s", got)
	}
	if got := rep.Criteria["BSK-2"].Status; got != "n/a" {
		t.Fatalf("BSK-2 = %s", got)
	}
	if !slices.Equal(rep.Owned(), []string{"PK-1", "PK-2", "BSK-1"}) {
		t.Fatalf("owned = %v", rep.Owned())
	}
}

func TestMissingTestFails(t *testing.T) {
	f := newFixture(t)
	f.jsTests("ios", "PK-1: a", "BSK-1: c")
	rep, iss := f.check("ios")
	if rep.Criteria["PK-2"].Status != "missing" || !hasMsg(iss.Errors, "missing test: PK-2") {
		t.Fatalf("status=%s errors=%v", rep.Criteria["PK-2"].Status, iss.Errors)
	}
}

func TestOrphanAndRemovedIDsFail(t *testing.T) {
	f := newFixture(t)
	f.jsTests("web", "PK-1: a", "PK-2: b", "BSK-1: c", "PK-9: gone", "PK-3: retired")
	_, iss := f.check("web")
	if !hasMsg(iss.Errors, "no criterion PK9") || !hasMsg(iss.Errors, "PK-3 is removed") {
		t.Fatalf("errors: %v", iss.Errors)
	}
}

func TestUnknownPrefixIsOnlyAWarning(t *testing.T) {
	f := newFixture(t)
	f.jsTests("web", "PK-1: a", "PK-2: b", "BSK-1: c", "UTF8 decoding")
	_, iss := f.check("web")
	if len(iss.Errors) > 0 || !hasMsg(iss.Warnings, "UTF8") {
		t.Fatalf("%+v", iss)
	}
}

func TestNameFormatsAcrossLanguages(t *testing.T) {
	f := newFixture(t)
	f.write("ios/PickerTests.swift", "func test_PK1_min() {}\nfunc testPK2Max() {}\n")
	f.write("ios/BasketTest.kt", "@Test fun `BSK-1 uses picker`() {}\n")
	f.write("ios/basket_test.go", "func TestBSK2_Merges(t *testing.T) {}\n")
	f.write("ios/test_x.py", "def test_PK11_not_a_prefix_match(): pass\n")
	f.write("ios/node_modules/dep/x.test.js", "test('PK-99: vendored', () => {})\n")
	rep, iss := f.check("ios")
	c := rep.Criteria
	if names := c["PK-1"].Tests; len(names) != 1 || names[0].Name != "test_PK1_min" || names[0].Line != 1 {
		t.Fatalf("PK-1 tests = %+v", names)
	}
	if c["PK-2"].Status != "covered" || c["BSK-1"].Status != "covered" || c["BSK-2"].Tests[0].Name != "TestBSK2_Merges" {
		t.Fatalf("%+v %+v %+v", c["PK-2"], c["BSK-1"], c["BSK-2"])
	}
	if !hasMsg(iss.Errors, "no criterion PK11") || hasMsg(iss.Errors, "PK99") {
		t.Fatalf("errors: %v", iss.Errors)
	}
}

func TestIDKey(t *testing.T) {
	cases := map[string]string{
		"QP-3: x": "QP3", "test_QP3_x": "QP3", "TestQP3X": "QP3", "testQP31": "QP31",
		"TestAPICART2_x": "APICART2", "API-CART-2: x": "APICART2", "QP-03 x": "QP3",
		"Totals": "", "TestCheckMissing": "", "lowercase qp-3": "", "QP3.1": "QP3",
	}
	for name, want := range cases {
		p, n, ok := IDKey(name)
		got := ""
		if ok {
			got = p + strconv.Itoa(n)
		}
		if got != want {
			t.Errorf("IDKey(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestJUnitResults(t *testing.T) {
	f := newFixture(t)
	f.jsTests("web", "PK-1: a", "PK-2: b", "BSK-1: c")
	f.write("junit.xml", `<testsuites><testsuite>
	  <testcase name="PK-1: a"/>
	  <testcase name="PK-2: b"><failure message="boom"/></testcase>
	</testsuite></testsuites>`)
	rep, iss := f.check("web", filepath.Join(f.root, "junit.xml"))
	got := []string{rep.Criteria["PK-1"].Status, rep.Criteria["PK-2"].Status, rep.Criteria["BSK-1"].Status}
	if !slices.Equal(got, []string{"pass", "failing", "not-run"}) || len(iss.Errors) != 2 {
		t.Fatalf("got %v, errors %v", got, iss.Errors)
	}
}

func TestGoJSONResults(t *testing.T) {
	f := newFixture(t)
	f.write("backend/b_test.go", "func TestBSK2_Merges(t *testing.T) {}\n")
	f.write("go.json", `{"Action":"run","Test":"TestBSK2_Merges"}
{"Action":"fail","Test":"TestBSK2_Merges/sub"}
{"Action":"pass","Test":"TestBSK2_Merges"}
`)
	rep, iss := f.check("backend", filepath.Join(f.root, "go.json"))
	if rep.Criteria["BSK-2"].Status != "pass" || len(iss.Errors) > 0 {
		t.Fatalf("%+v %v", rep.Criteria["BSK-2"], iss.Errors)
	}
}

func TestUnknownPlatformOrMissingFolder(t *testing.T) {
	f := newFixture(t)
	s, iss := f.lint(false)
	if _, err := CheckPlatform(s, "tv", nil, iss); err == nil || !strings.Contains(err.Error(), "not a platform in verity.json") {
		t.Fatalf("err = %v", err)
	}
	if _, err := CheckPlatform(s, "android", nil, iss); err == nil || !strings.Contains(err.Error(), "no android/ folder") {
		t.Fatalf("err = %v", err)
	}
}

func TestPlatformsAndGroupsComeFromConfig(t *testing.T) {
	f := newFixture(t)
	f.write("verity.json", `{"platforms":[{"name":"backend","stack":"go"},{"name":"tv","stack":"node","groups":["clients","big-screen"]}]}`)
	f.jsTests("tv", "PK-1: a", "PK-2: b", "BSK-1: c")
	rep, iss := f.check("tv")
	if len(iss.Errors) > 0 || len(rep.Owned()) != 3 {
		t.Fatalf("%v %v", iss.Errors, rep.Owned())
	}
	s, _ := f.lint(false)
	if !s.Config.IsOwnerTerm("big-screen") || !slices.Equal(s.Config.Expand("clients"), []string{"tv"}) {
		t.Fatalf("groups: %v", s.Config.Expand("clients"))
	}
}

func TestNoDefaultPlatforms(t *testing.T) {
	f := newFixture(t)
	f.write("verity.json", `{"platforms": []}`)
	s, iss := f.lint(false)
	// clients is always a valid owner, so the spec can be written before any platform exists.
	if hasMsg(iss.Errors, "owner 'clients'") || !hasMsg(iss.Errors, "owner 'backend' is not a platform") {
		t.Fatalf("errors: %v", iss.Errors)
	}
	if _, err := CheckPlatform(s, "web", nil, iss); err == nil || !strings.Contains(err.Error(), "init-platform web") {
		t.Fatalf("err = %v", err)
	}
}

func TestConfigValidation(t *testing.T) {
	cases := map[string]string{
		`{"platforms": [], "colour": 1}`:                                                      `unknown field "colour"`,
		`{"platforms": [{"name": "web", "stack": "rust"}]}`:                                   "stack 'rust'",
		`{"platforms": [{"name": "web", "stack": "custom"}]}`:                                 "needs 'test' and 'results'",
		`{"platforms": [{"name": "Web", "stack": "node"}]}`:                                   "platform name 'Web'",
		`{"platforms": [{"name": "web", "stack": "node"}, {"name": "web", "stack": "node"}]}`: "listed twice",
		`{"platforms": [{"name": "clients", "stack": "node"}]}`:                               "both a platform and a group",
		`{"platforms": [{"name": "spec", "stack": "node"}]}`:                                  "reserved",
		`{"platforms": [], "ignore_prefixes": ["utf"]}`:                                       "ignore_prefixes entry 'utf'",
		`{"platforms": [{"name":"backend","stack":"go"}], "ignore_prefixes": ["PK"]}`:         "is the spec prefix 'PK'",
	}
	for cfg, want := range cases {
		f := newFixture(t)
		f.write("verity.json", cfg)
		iss := &Issues{}
		s, err := Load(f.root, iss)
		if err != nil {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s: err %v, want %q", cfg, err, want)
			}
			continue
		}
		Lint(s, iss, false)
		if !hasMsg(iss.Errors, want) {
			t.Errorf("%s: want error %q, got %v", cfg, want, iss.Errors)
		}
	}
}

func TestLegacySpecJSONAndMissingConfig(t *testing.T) {
	f := newFixture(t)
	f.write("spec/spec.json", `{}`)
	if _, err := Load(f.root, &Issues{}); err == nil || !strings.Contains(err.Error(), "spec/spec.json is no longer used") {
		t.Fatalf("err = %v", err)
	}
	if _, err := FindRoot(t.TempDir()); err == nil || !strings.Contains(err.Error(), "no verity.json") {
		t.Fatalf("FindRoot err = %v", err)
	}
	sub := filepath.Join(f.root, "web", "src")
	_ = os.MkdirAll(sub, 0o755)
	if root, err := FindRoot(sub); err != nil || root != f.root {
		t.Fatalf("FindRoot = %q, %v", root, err)
	}
}

// ---- parity

func TestParity(t *testing.T) {
	f := newFixture(t)
	f.jsTests("web", "PK-1: a")
	f.write("backend/b_test.go", "func TestBSK2_Merges(t *testing.T) {}\n")
	s, _ := f.lint(false)
	reports := map[string]*Report{}
	for _, pl := range []string{"backend", "web"} {
		rep, err := CheckPlatform(s, pl, nil, &Issues{})
		if err != nil {
			t.Fatal(err)
		}
		reports[pl] = rep
	}
	p := BuildParity(s, []string{"backend", "web", "ios"}, reports)
	if p.Cells["PK-1"]["web"] != "covered" || p.Cells["PK-2"]["web"] != "missing" ||
		p.Cells["BSK-2"]["web"] != "n/a" || p.Cells["PK-1"]["ios"] != "no folder" {
		t.Fatalf("cells: %v", p.Cells)
	}
	if _, ok := p.Cells["PK-3"]; ok {
		t.Fatal("removed criterion in matrix")
	}
	if s := p.Summary["web"]; s.Owned != 3 || s.Pass != 1 || s.Gaps != 2 || s.Ready {
		t.Fatalf("web summary %+v", s)
	}
	if !p.Summary["backend"].Ready {
		t.Fatal("backend should be ready")
	}
	md := p.Markdown()
	for _, want := range []string{"| **PK-2** Value never above max | · n/a | ⚠️ missing | – no folder |", "| **At parity (pass/owned)** | 1/1 | 1/3, 2 gap(s) | – |"} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown lacks %q:\n%s", want, md)
		}
	}
}

// ---- results matched by ID, counted per criterion

func fixtureResults(t *testing.T, name string) string {
	p, err := filepath.Abs(filepath.Join("testdata", "results", name))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestJestJUnitWithDescribePrefixes(t *testing.T) {
	f := newFixture(t)
	f.write("web/picker.test.ts", `describe('Picker', () => {
  test('PK-1: value never below min', () => {});
  describe('bounds', () => { test('PK-2: value never above max', () => {}); });
});
describe('Basket', () => {
  describe('HTTP2 client', () => { test('BSK-1: uses picker', () => {}); });
  test('renders empty state', () => {});
});
`)
	rep, iss := f.check("web", fixtureResults(t, "jest-junit.xml"))
	if len(iss.Errors) > 0 {
		t.Fatalf("errors: %v", iss.Errors)
	}
	for _, id := range []string{"PK-1", "PK-2", "BSK-1"} {
		if got := rep.Criteria[id].Status; got != "pass" {
			t.Errorf("%s = %s, want pass", id, got)
		}
	}
}

func TestXCTestJUnitWithParens(t *testing.T) {
	f := newFixture(t)
	f.write("ios/PickerTests.swift", "func test_PK1_min() {}\nfunc testPK2Max() {}\n")
	f.write("ios/BasketTests.swift", "func test_BSK1_usesPicker() {}\n")
	rep, iss := f.check("ios", fixtureResults(t, "xctest-junit.xml"))
	if len(iss.Errors) > 0 {
		t.Fatalf("errors: %v", iss.Errors)
	}
	for _, id := range []string{"PK-1", "PK-2", "BSK-1"} {
		if got := rep.Criteria[id].Status; got != "pass" {
			t.Errorf("%s = %s, want pass", id, got)
		}
	}
}

func goJSON(events ...string) string {
	var b strings.Builder
	for _, e := range events {
		name, action, _ := strings.Cut(e, "=")
		b.WriteString(`{"Action":"` + action + `","Test":"` + name + "\"}\n")
	}
	return b.String()
}

func TestResultCountsPerCriterion(t *testing.T) {
	cases := []struct {
		name    string
		results string
		want    string
		errSub  string
	}{
		{"all ran and passed", goJSON("TestBSK2_Merges=pass", "TestBSK2_Concurrent=pass"), "pass", ""},
		// One passing test must not hide one that never ran.
		{"one of two ran", goJSON("TestBSK2_Merges=pass"), "not-run", "2 test(s) in source (TestBSK2_Merges, TestBSK2_Concurrent) but only 1 passing"},
		{"one of two failed", goJSON("TestBSK2_Merges=pass", "TestBSK2_Concurrent=fail"), "failing", "failing: BSK-2 – TestBSK2_Concurrent"},
		{"one skipped", goJSON("TestBSK2_Merges=pass", "TestBSK2_Concurrent=skip"), "not-run", "skipped: TestBSK2_Concurrent"},
		{"none ran", goJSON("TestOther=pass"), "not-run", "no results"},
		// Names differ from source (e.g. renamed by a reporter); matching is by ID, so counts decide.
		{"renamed results", goJSON("TestBSK2_A=pass", "TestBSK2_B=pass"), "pass", ""},
		{"extra results are fine", goJSON("TestBSK2_Merges=pass", "TestBSK2_Concurrent=pass", "TestBSK2_Merges=pass"), "pass", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.write("backend/b_test.go", "func TestBSK2_Merges(t *testing.T) {}\nfunc TestBSK2_Concurrent(t *testing.T) {}\n")
			f.write("go.json", tc.results)
			rep, iss := f.check("backend", filepath.Join(f.root, "go.json"))
			if got := rep.Criteria["BSK-2"].Status; got != tc.want {
				t.Fatalf("status = %s, want %s (errors %v)", got, tc.want, iss.Errors)
			}
			if tc.errSub == "" && len(iss.Errors) > 0 {
				t.Fatalf("unexpected errors: %v", iss.Errors)
			}
			if tc.errSub != "" && !hasMsg(iss.Errors, tc.errSub) {
				t.Fatalf("want error containing %q, got %v", tc.errSub, iss.Errors)
			}
		})
	}
}

func TestResultsWithoutSourceTestStillCount(t *testing.T) {
	f := newFixture(t)
	f.write("backend/gen_test.go", "// tests generated at runtime\n")
	f.write("go.json", goJSON("TestBSK2_Generated=pass"))
	rep, iss := f.check("backend", filepath.Join(f.root, "go.json"))
	if rep.Criteria["BSK-2"].Status != "pass" || len(iss.Errors) > 0 {
		t.Fatalf("%+v %v", rep.Criteria["BSK-2"], iss.Errors)
	}
}

func TestOrphanReportedOnceAcrossSourceAndResults(t *testing.T) {
	f := newFixture(t)
	f.jsTests("web", "PK-1: a", "PK-2: b", "BSK-1: c", "PK-9: gone")
	f.write("junit.xml", `<testsuites><testsuite>
	  <testcase name="PK-1: a"/><testcase name="PK-2: b"/><testcase name="BSK-1: c"/>
	  <testcase name="PK-9: gone"/><testcase name="Suite PK-3: retired"/>
	</testsuite></testsuites>`)
	_, iss := f.check("web", filepath.Join(f.root, "junit.xml"))
	if len(iss.Errors) != 2 || !hasMsg(iss.Errors, "no criterion PK9") || !hasMsg(iss.Errors, "PK-3 is removed") {
		t.Fatalf("errors: %v", iss.Errors)
	}
}

func TestResultIDKey(t *testing.T) {
	known := func(p string) bool { return p == "QP" || p == "APICART" }
	cases := map[string]string{
		"QP-3: x":                        "QP3",
		"QuantityPicker QP-3: x":         "QP3",
		"Picker › bounds › QP-3 x":       "QP3",
		"PickerTests.test_QP3_x()":       "QP3",
		"PickerTests/testQP3X()":         "QP3",
		"test_QP3_cannotIncrease()":      "QP3",
		"HTTP2 client QP-3: x":           "QP3",
		"Cart API-CART-2: 409":           "APICART2",
		"QP-3 picker API-CART-2: adds":   "APICART2", // last ID wins
		"renders QP3x inline":            "QP3",
		"no id here":                     "",
		"XQP3 is not a word-start match": "",
	}
	for name, want := range cases {
		p, n, ok := ResultIDKey(name, known)
		got := ""
		if ok {
			got = p + strconv.Itoa(n)
		}
		if got != want {
			t.Errorf("ResultIDKey(%q) = %q, want %q", name, got, want)
		}
	}
}

// ---- retiring criteria

func TestReplacedBy(t *testing.T) {
	f := newFixture(t)
	f.write("spec/components/picker.md", strings.Replace(component,
		"- PK-3: Retired\n  status: removed", "- PK-3: Retired\n  status: removed\n  replaced_by: PK-2", 1))
	f.jsTests("web", "PK-1: a", "PK-2: b", "BSK-1: c", "PK-3: old")
	_, iss := f.check("web")
	if len(iss.Errors) != 1 || !strings.Contains(iss.Errors[0], "PK-3 is removed, replaced by PK-2") {
		t.Fatalf("errors: %v", iss.Errors)
	}

	for attrs, want := range map[string]string{
		"status: removed\n  replaced_by: PK-9": "replaced_by 'PK-9', which does not exist",
		"status: removed\n  replaced_by: PK-3": "replaced_by 'PK-3', which is itself removed",
		"owner: clients\n  replaced_by: PK-2":  "has replaced_by but is not 'status: removed'",
	} {
		f.write("spec/components/picker.md", strings.Replace(component, "status: removed", attrs, 1))
		if _, iss := f.lint(false); !hasMsg(iss.Errors, want) {
			t.Errorf("%q: want %q, got %v", attrs, want, iss.Errors)
		}
	}
}

func TestIgnorePrefixesSilenceWarnings(t *testing.T) {
	f := newFixture(t)
	f.write("verity.json", `{"platforms":[{"name":"web","stack":"node","groups":["clients"]}],"ignore_prefixes":["UTF"]}`)
	f.jsTests("web", "PK-1: a", "PK-2: b", "BSK-1: c", "UTF8 decoding", "HTTP2 client")
	_, iss := f.check("web")
	if hasMsg(iss.Warnings, "UTF8") || !hasMsg(iss.Warnings, "HTTP2") {
		t.Fatalf("warnings: %v", iss.Warnings)
	}
}

// ---- which criterion a result belongs to

func TestIDInDescribeTitleDoesNotClaimResult(t *testing.T) {
	f := newFixture(t)
	// QP-style trap: the describe title carries PK-1, the test inside covers BSK-1.
	// PK-1 also has its own test, which never ran.
	f.write("web/app.test.ts", `describe('PK-1 picker', () => {
  test('BSK-1 adds item', () => {});
  test('PK-1: never below min', () => {});
});
test('PK-2: never above max', () => {});
`)
	f.write("junit.xml", `<testsuites><testsuite>
	  <testcase name="PK-1 picker BSK-1 adds item"/>
	  <testcase name="PK-2: never above max"/>
	</testsuite></testsuites>`)
	rep, iss := f.check("web", filepath.Join(f.root, "junit.xml"))
	if got := rep.Criteria["BSK-1"].Status; got != "pass" {
		t.Errorf("BSK-1 = %s", got)
	}
	if got := rep.Criteria["PK-1"].Status; got != "not-run" {
		t.Errorf("PK-1 = %s; the describe title must not make up for its test that never ran", got)
	}
	if len(iss.Warnings) > 0 {
		t.Errorf("matched to a source test, so no warnings expected: %v", iss.Warnings)
	}
}

func TestTitleMentioningAnotherIDStaysWithItsTest(t *testing.T) {
	f := newFixture(t)
	f.jsTests("web", "PK-1: clamps like PK-2", "PK-2: b", "BSK-1: c")
	f.write("junit.xml", `<testsuites><testsuite>
	  <testcase name="Picker PK-1: clamps like PK-2"/><testcase name="PK-2: b"/><testcase name="BSK-1: c"/>
	</testsuite></testsuites>`)
	rep, iss := f.check("web", filepath.Join(f.root, "junit.xml"))
	if rep.Criteria["PK-1"].Status != "pass" || len(rep.Criteria["PK-2"].Results) != 1 || len(iss.Errors) > 0 {
		t.Fatalf("PK-1=%s PK-2 results=%v errors=%v", rep.Criteria["PK-1"].Status, rep.Criteria["PK-2"].Results, iss.Errors)
	}
}

func TestUnmatchedResultsUseLastIDAndWarn(t *testing.T) {
	f := newFixture(t)
	f.jsTests("web", "PK-1: a", "PK-2: b")
	// BSK-1's test is written in a form the scanner doesn't recognize, so only its result is seen.
	f.write("web/gen.test.ts", "cases.forEach(c => test(c.name, () => {}));\n")
	f.write("junit.xml", `<testsuites><testsuite>
	  <testcase name="PK-1: a"/><testcase name="PK-2: b"/>
	  <testcase name="PK-1 suite BSK-1 generated"/>
	</testsuite></testsuites>`)
	rep, iss := f.check("web", filepath.Join(f.root, "junit.xml"))
	if rep.Criteria["BSK-1"].Status != "pass" || len(rep.Criteria["PK-1"].Results) != 1 {
		t.Fatalf("BSK-1=%s PK-1 results=%v", rep.Criteria["BSK-1"].Status, rep.Criteria["PK-1"].Results)
	}
	for _, want := range []string{"names several criteria (PK1, BSK1); counted for BSK-1", "for BSK-1 has no matching source test; the scanner may not recognize"} {
		if !hasMsg(iss.Warnings, want) {
			t.Errorf("missing warning %q in %v", want, iss.Warnings)
		}
	}
}

func TestResultsFolder(t *testing.T) {
	f := newFixture(t)
	f.write("android/PickerTest.kt", "@Test fun PK1_min() {}\n@Test fun `PK-2 max`() {}\n@Test fun BSK1_uses() {}\n")
	f.write("results/TEST-PickerTest.xml", `<testsuite><testcase name="PK1_min()"/><testcase name="PK-2 max()"/></testsuite>`)
	f.write("results/sub/TEST-Other.xml", `<testsuite><testcase name="BSK1_uses()"/></testsuite>`)
	rep, iss := f.check("android", filepath.Join(f.root, "results"))
	if len(iss.Errors) > 0 || rep.Criteria["BSK-1"].Status != "pass" {
		t.Fatalf("errors %v, BSK-1 %s", iss.Errors, rep.Criteria["BSK-1"].Status)
	}
	// A missing results file means no results: tests that should have run show as not run.
	s, _ := f.lint(false)
	iss = &Issues{}
	rep, err := CheckPlatform(s, "android", []string{filepath.Join(f.root, "nope.xml")}, iss)
	if err != nil || rep.Criteria["PK-1"].Status != "not-run" || !hasMsg(iss.Warnings, "nope.xml not found; treating it as no results") {
		t.Fatalf("err %v, PK-1 %s, warnings %v", err, rep.Criteria["PK-1"].Status, iss.Warnings)
	}
}

// ---- parity reads the per-criterion report

func TestParityFromResults(t *testing.T) {
	f := newFixture(t)
	f.jsTests("web", "PK-1: a", "PK-2: b", "BSK-1: c")
	f.write("web.xml", `<testsuites><testsuite>
	  <testcase name="PK-1: a"/><testcase name="PK-2: b"><failure/></testcase>
	</testsuite></testsuites>`)
	f.write("backend/b_test.go", "func TestBSK2_Merges(t *testing.T) {}\n")
	f.write("backend.json", goJSON("TestBSK2_Merges=pass"))
	s, _ := f.lint(false)
	web, _ := CheckPlatform(s, "web", []string{filepath.Join(f.root, "web.xml")}, &Issues{})
	backend, _ := CheckPlatform(s, "backend", []string{filepath.Join(f.root, "backend.json")}, &Issues{})
	p := BuildParity(s, []string{"backend", "web", "ios"}, map[string]*Report{"web": web, "backend": backend})
	got := []string{p.Cells["PK-1"]["web"], p.Cells["PK-2"]["web"], p.Cells["BSK-1"]["web"], p.Cells["BSK-2"]["backend"], p.Cells["PK-1"]["ios"]}
	if !slices.Equal(got, []string{"pass", "failing", "not-run", "pass", "no folder"}) {
		t.Fatalf("cells %v", got)
	}
	if s := p.Summary["web"]; s.Owned != 3 || s.Pass != 1 || s.Gaps != 2 {
		t.Fatalf("web summary %+v", s)
	}
	md := p.Markdown()
	if !strings.Contains(md, "| **PK-2** Value never above max | · n/a | ❌ failing | – no folder |") {
		t.Fatalf("markdown:\n%s", md)
	}
}

// ---- fixture spec folders (testdata/fixtures): one passes, each other fails for one reason

func TestFixtureFolders(t *testing.T) {
	cases := []struct {
		dir    string
		errors []string // each must appear; no other errors allowed
	}{
		{"passing", nil},
		{"missing-test", []string{"missing test: PK-2 (spec/components/picker.md:7)"}},
		{"orphan-test", []string{"orphan test web/app.test.ts:4 'PK-3: a criterion that no longer exists': no criterion PK3"}},
		{"broken-link", []string{"spec/features/basket.md:5: link [[Pickr]] does not resolve"}},
	}
	for _, tc := range cases {
		t.Run(tc.dir, func(t *testing.T) {
			root, _ := filepath.Abs(filepath.Join("testdata", "fixtures", tc.dir))
			iss := &Issues{}
			s, err := Load(root, iss)
			if err != nil {
				t.Fatal(err)
			}
			Lint(s, iss, false)
			if _, err := CheckPlatform(s, "web", nil, iss); err != nil {
				t.Fatal(err)
			}
			if len(iss.Errors) != len(tc.errors) {
				t.Fatalf("want %d error(s), got %v", len(tc.errors), iss.Errors)
			}
			for _, want := range tc.errors {
				if !hasMsg(iss.Errors, want) {
					t.Errorf("missing error %q in %v", want, iss.Errors)
				}
			}
		})
	}
}

// ---- pending: criteria a platform may be missing for now

func withPending(f *fixture, pending string) {
	f.write("verity.json", strings.Replace(config, "\n  ]\n}", "\n  ],\n  \"pending\": "+pending+"\n}", 1))
}

func TestPendingStatuses(t *testing.T) {
	f := newFixture(t)
	withPending(f, `{"web": ["PK-2", "BSK-1"]}`)
	f.jsTests("web", "PK-1: a")
	rep, iss := f.check("web")
	if rep.Criteria["PK-2"].Status != "pending" || rep.Criteria["BSK-1"].Status != "pending" || len(iss.Errors) > 0 {
		t.Fatalf("PK-2=%s BSK-1=%s errors=%v", rep.Criteria["PK-2"].Status, rep.Criteria["BSK-1"].Status, iss.Errors)
	}

	// Not pending and missing: still an error.
	f.jsTests("web", "PK-2: b")
	_, iss = f.check("web")
	if !hasMsg(iss.Errors, "missing test: PK-1") {
		t.Fatalf("errors %v", iss.Errors)
	}

	// Pending but now has a test: remove it from pending.
	f.jsTests("web", "PK-1: a", "PK-2: b")
	_, iss = f.check("web")
	if len(iss.Errors) != 1 || !strings.Contains(iss.Errors[0], "PK-2 has a test on web now; remove it from pending") {
		t.Fatalf("errors %v", iss.Errors)
	}
	f.write("junit.xml", `<testsuites><testsuite><testcase name="PK-1: a"/><testcase name="PK-2: b"/></testsuite></testsuites>`)
	_, iss = f.check("web", filepath.Join(f.root, "junit.xml"))
	if len(iss.Errors) != 1 || !strings.Contains(iss.Errors[0], "PK-2 passes on web; remove it from pending") {
		t.Fatalf("errors %v", iss.Errors)
	}

	// Pending never hides a failing test or an orphan.
	f.write("junit.xml", `<testsuites><testsuite><testcase name="PK-1: a"/><testcase name="PK-2: b"><failure/></testcase></testsuite></testsuites>`)
	_, iss = f.check("web", filepath.Join(f.root, "junit.xml"))
	if !hasMsg(iss.Errors, "failing: PK-2") {
		t.Fatalf("errors %v", iss.Errors)
	}
	f.jsTests("web", "PK-1: a", "PK-9: gone")
	_, iss = f.check("web")
	if !hasMsg(iss.Errors, "no criterion PK9") {
		t.Fatalf("errors %v", iss.Errors)
	}
}

func TestPendingEntriesMustStillApply(t *testing.T) {
	f := newFixture(t)
	withPending(f, `{"web": ["PK-1", "PK-1", "PK-3", "PK-9", "BSK-2"], "tv": ["PK-1"]}`)
	_, iss := f.lint(false)
	for _, want := range []string{"pending for web lists PK-1 twice", "PK-3, which is removed", "PK-9, which does not exist",
		"BSK-2, which web doesn't own", "pending lists 'tv', which is not a platform"} {
		if !hasMsg(iss.Errors, want) {
			t.Errorf("missing %q in %v", want, iss.Errors)
		}
	}
}

func TestPendingAddRemovePrune(t *testing.T) {
	f := newFixture(t)
	f.jsTests("web", "PK-1: a")
	s, _ := f.lint(false)
	// Default platforms: every owner without a test. web has PK-1, so only ios and android.
	added, err := PendingAdd(s, []string{"PK-1", "PK-2"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(added["web"], []string{"PK-2"}) || !slices.Equal(added["ios"], []string{"PK-1", "PK-2"}) || added["backend"] != nil {
		t.Fatalf("added %v", added)
	}
	if _, err := PendingAdd(s, []string{"BSK-2"}, []string{"web"}); err == nil || !strings.Contains(err.Error(), "web doesn't own BSK-2") {
		t.Fatalf("err %v", err)
	}
	if _, err := PendingAdd(s, []string{"PK-3"}, nil); err == nil || !strings.Contains(err.Error(), "not an active criterion") {
		t.Fatalf("err %v", err)
	}
	if got := PendingRemove(s, []string{"PK-1"}, []string{"ios"}); !slices.Equal(got["ios"], []string{"PK-1"}) {
		t.Fatalf("removed %v", got)
	}
	if err := s.Config.Save(f.root); err != nil {
		t.Fatal(err)
	}

	f.jsTests("web", "PK-1: a", "PK-2: b") // web now has PK-2's test
	s, _ = f.lint(false)
	if got := PendingPrune(s); !slices.Equal(got["web"], []string{"PK-2"}) || got["ios"] != nil {
		t.Fatalf("pruned %v", got)
	}
	if _, ok := s.Config.Pending["web"]; ok {
		t.Fatal("empty list should be dropped")
	}
	if !slices.Equal(s.Config.Pending["ios"], []string{"PK-2"}) {
		t.Fatalf("ios pending %v", s.Config.Pending["ios"])
	}
}

func TestPendingCanOnlyShrink(t *testing.T) {
	f := newFixture(t)
	withPending(f, `{"ios": ["PK-2"]}`)
	git := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", f.root}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q")
	git("add", ".")
	git("commit", "-qm", "base")

	// Allowed: still pending, a new criterion, a new platform. Not allowed: PK-1 on web.
	f.write("spec/components/picker.md", strings.Replace(component, "## Used by", "- PK-4: New rule\n  owner: clients\n\n## Used by", 1))
	f.write("verity.json", strings.Replace(config, `{"name": "android", "stack": "gradle", "groups": ["clients"]}`,
		`{"name": "android", "stack": "gradle", "groups": ["clients"]},
    {"name": "tv", "stack": "node", "groups": ["clients"]}`, 1))
	withPendingCfg := func(pending string) {
		data, _ := os.ReadFile(filepath.Join(f.root, "verity.json"))
		f.write("verity.json", strings.Replace(string(data), "\n  ]\n}", "\n  ],\n  \"pending\": "+pending+"\n}", 1))
	}
	withPendingCfg(`{"ios": ["PK-2", "PK-4"], "web": ["PK-1", "PK-4"], "tv": ["PK-1", "PK-2"]}`)
	s, iss := f.lint(false)
	CheckAgainst(s, "HEAD", iss)
	var shrink []string
	for _, e := range iss.Errors {
		if strings.Contains(e, "Pending can only shrink") {
			shrink = append(shrink, e)
		}
	}
	if len(shrink) != 1 || !strings.Contains(shrink[0], "PK-1 is pending for web, but web already had to implement it at HEAD") {
		t.Fatalf("shrink errors %v (all: %v)", shrink, iss.Errors)
	}
}

func TestParityShowsPending(t *testing.T) {
	f := newFixture(t)
	withPending(f, `{"web": ["PK-2"]}`)
	f.jsTests("web", "PK-1: a", "BSK-1: c")
	s, _ := f.lint(false)
	web, _ := CheckPlatform(s, "web", nil, &Issues{})
	p := BuildParity(s, []string{"web"}, map[string]*Report{"web": web})
	sum := p.Summary["web"]
	if p.Cells["PK-2"]["web"] != "pending" || sum.Pending != 1 || sum.Gaps != 0 || sum.Ready {
		t.Fatalf("cell %s, summary %+v", p.Cells["PK-2"]["web"], sum)
	}
	md := p.Markdown()
	for _, want := range []string{"| **PK-2** Value never above max | ⏳ pending |", "| **At parity (pass/owned)** | 2/3, 1 pending |"} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown lacks %q:\n%s", want, md)
		}
	}
}
