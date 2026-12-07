package core

import (
	"bufio"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

var (
	skipDirs   = []string{"node_modules", "build", "dist", "DerivedData", "vendor", "Pods", "venv", "target", "__pycache__", "out"}
	testFileRe = regexp.MustCompile(`(_test\.go|\.(test|spec)\.[cm]?[jt]sx?|Tests?\.swift|Tests?\.kt|Tests?\.java|_test\.py)$|^test_.*\.py$`)
	jsTestRe   = regexp.MustCompile("\\b(?:test|it)(?:\\.(?:only|skip|todo|concurrent))?\\s*\\(\\s*(?:'([^']+)'|\"([^\"]+)\"|`([^`]+)`)")
	extractors = map[string][]*regexp.Regexp{
		".go":    {regexp.MustCompile(`(?m)^func\s+(Test\w+)\s*\(`)},
		".swift": {regexp.MustCompile(`func\s+(test\w+)\s*\(`)},
		".kt":    {regexp.MustCompile("fun\\s+`([^`]+)`\\s*\\("), regexp.MustCompile(`fun\s+(\w+)\s*\(`)},
		".java":  {regexp.MustCompile(`void\s+(\w+)\s*\(`)},
		".py":    {regexp.MustCompile(`def\s+(test\w+)\s*\(`)},
	}
	namePrefixes = []string{"test_", "Test_", "Test", "test"}
	idTokenRe    = regexp.MustCompile(`^((?:[A-Z]+-?)+?)-?(\d+)`)
)

// IDKey turns a test name into a normalized criterion key:
// "test_QP3_x", "QP-3: x" and "TestQP3X" all give ("QP", 3). Hyphens are dropped: "APICART2" -> ("APICART", 2).
func IDKey(name string) (prefix string, num int, ok bool) {
	for _, pre := range namePrefixes {
		if strings.HasPrefix(name, pre) && len(name) > len(pre) {
			name = name[len(pre):]
			break
		}
	}
	m := idTokenRe.FindStringSubmatch(name)
	if m == nil {
		return "", 0, false
	}
	n, err := strconv.Atoi(m[2])
	if err != nil {
		return "", 0, false
	}
	return strings.ReplaceAll(m[1], "-", ""), n, true
}

// TestRef is one test found in a platform folder or in a results file.
type TestRef struct {
	Name string `json:"name"`
	File string `json:"file,omitempty"`
	Line int    `json:"line,omitempty"`
}

// ScanTests finds test names in a platform folder's test files.
func ScanTests(dir string) ([]TestRef, error) {
	var found []TestRef
	err := filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() {
			if path != dir && (strings.HasPrefix(e.Name(), ".") || slices.Contains(skipDirs, e.Name())) {
				return filepath.SkipDir
			}
			return nil
		}
		if !testFileRe.MatchString(e.Name()) {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		text := string(data)
		rel, _ := filepath.Rel(dir, path)
		rel = filepath.ToSlash(rel)
		lineAt := func(i int) int { return strings.Count(text[:i], "\n") + 1 }
		res, ok := extractors[filepath.Ext(path)]
		if !ok { // JS / TS family
			for _, m := range jsTestRe.FindAllStringSubmatchIndex(text, -1) {
				for g := 1; g <= 3; g++ {
					if m[2*g] >= 0 {
						found = append(found, TestRef{Name: text[m[2*g]:m[2*g+1]], File: rel, Line: lineAt(m[0])})
					}
				}
			}
			return nil
		}
		for _, re := range res {
			for _, m := range re.FindAllStringSubmatchIndex(text, -1) {
				found = append(found, TestRef{Name: text[m[2]:m[3]], File: rel, Line: lineAt(m[0])})
			}
		}
		return nil
	})
	return found, err
}

// Result is one test outcome from a results file.
type Result struct {
	Name   string `json:"name"`
	Status string `json:"status"` // pass | fail | skip
}

// expandResultPaths replaces each folder with the .xml and .json files under it
// (Gradle writes one JUnit file per test class).
func expandResultPaths(paths []string) ([]string, error) {
	var out []string
	for _, p := range paths {
		st, err := os.Stat(p)
		if os.IsNotExist(err) {
			continue // no results: every test that should have run will show as not run
		}
		if err != nil {
			return nil, err
		}
		if !st.IsDir() {
			out = append(out, p)
			continue
		}
		err = filepath.WalkDir(p, func(path string, e fs.DirEntry, err error) error {
			if err == nil && !e.IsDir() && (strings.HasSuffix(path, ".xml") || strings.HasSuffix(path, ".json")) {
				out = append(out, path)
			}
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// LoadResults reads JUnit XML or `go test -json` output; a folder means every such file in it. Every testcase is kept, duplicates
// included, because a criterion's results are counted against its source tests.
func LoadResults(paths []string) ([]Result, error) {
	var results []Result
	paths, err := expandResultPaths(paths)
	if err != nil {
		return nil, err
	}
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		if bytes.HasPrefix(bytes.TrimSpace(data), []byte("<")) {
			dec := xml.NewDecoder(bytes.NewReader(data))
			name, status, in := "", "", false
			for {
				tok, err := dec.Token()
				if err == io.EOF {
					break
				}
				if err != nil {
					return nil, fmt.Errorf("%s: %w", p, err)
				}
				switch t := tok.(type) {
				case xml.StartElement:
					switch t.Name.Local {
					case "testcase":
						in, status, name = true, "pass", ""
						for _, a := range t.Attr {
							if a.Name.Local == "name" {
								name = a.Value
							}
						}
					case "failure", "error":
						if in {
							status = "fail"
						}
					case "skipped":
						if in && status != "fail" {
							status = "skip"
						}
					}
				case xml.EndElement:
					if t.Name.Local == "testcase" && in {
						results = append(results, Result{name, status})
						in = false
					}
				}
			}
			continue
		}
		sc := bufio.NewScanner(bytes.NewReader(data))
		sc.Buffer(make([]byte, 1024*1024), 16*1024*1024)
		for sc.Scan() {
			var ev struct{ Action, Test string }
			if json.Unmarshal(sc.Bytes(), &ev) != nil {
				continue
			}
			// Subtests ("TestX/case") belong to their parent test; count the parent once.
			if ev.Test != "" && !strings.Contains(ev.Test, "/") &&
				(ev.Action == "pass" || ev.Action == "fail" || ev.Action == "skip") {
				results = append(results, Result{ev.Test, ev.Action})
			}
		}
	}
	return results, nil
}

// resultSeparators mark where an ID may start inside a result name, after the
// describe blocks, class names or file paths that reporters put in front of it.
const resultSeparators = " ./:>›#|[(\t"

// IDKey pair, normalized: prefix without hyphens and the number.
type idKey struct {
	prefix string
	num    int
}

// ResultIDKeys finds every criterion ID in a result name that starts after a separator,
// for prefixes the spec uses: "QuantityPicker QP-3: x" (Jest describe prefix),
// "PickerTests.test_QP3_x()" (XCTest), "HTTP2 client QP-3: x" (unknown HTTP is skipped).
func ResultIDKeys(name string, known func(prefix string) bool) []idKey {
	var keys []idKey
	prev := rune(-1)
	for i, r := range name {
		if prev == -1 || strings.ContainsRune(resultSeparators, prev) {
			if p, n, ok := IDKey(name[i:]); ok && known(p) {
				keys = append(keys, idKey{p, n})
			}
		}
		prev = r
	}
	return keys
}

// ResultIDKey returns the last ID in a result name: the one closest to the test's own title.
func ResultIDKey(name string, known func(prefix string) bool) (prefix string, num int, ok bool) {
	keys := ResultIDKeys(name, known)
	if len(keys) == 0 {
		return "", 0, false
	}
	k := keys[len(keys)-1]
	return k.prefix, k.num, true
}

// normalizeResultName drops the "()" XCTest and JUnit 5 put after method names.
func normalizeResultName(name string) string {
	return strings.TrimSuffix(strings.TrimSpace(name), "()")
}

// matchSource finds the source test a result came from: the longest source name that the
// result name equals or ends with, after a separator. Reporters prepend describe titles and
// class names but keep the test's own name at the end.
func matchSource(result string, sources []string) (int, bool) {
	best, bestLen := -1, -1
	for i, src := range sources {
		if src == "" || len(src) <= bestLen {
			continue
		}
		if result == src {
			best, bestLen = i, len(src)
			continue
		}
		if strings.HasSuffix(result, src) {
			before, _ := utf8.DecodeLastRuneInString(result[:len(result)-len(src)])
			if strings.ContainsRune(resultSeparators, before) {
				best, bestLen = i, len(src)
			}
		}
	}
	return best, best >= 0
}

// CriterionResult is one row of a platform report.
type CriterionResult struct {
	Title   string    `json:"title"`
	Page    string    `json:"page"`
	Line    int       `json:"line"`
	Owners  []string  `json:"owners"`
	Level   string    `json:"level,omitempty"`
	Note    string    `json:"note,omitempty"`    // this platform's note
	Status  string    `json:"status"`            // pass failing not-run missing pending covered n/a removed
	Tests   []TestRef `json:"tests"`             // found in source
	Results []Result  `json:"results,omitempty"` // found in results files, matched by ID
}

// Report is the result of checking one platform folder.
type Report struct {
	Platform     string                      `json:"platform"`
	Folder       string                      `json:"folder"`
	ResultsGiven bool                        `json:"results_given"`
	Order        []string                    `json:"order"`
	Criteria     map[string]*CriterionResult `json:"criteria"`
	Issues
}

// Owned returns the IDs of the criteria this platform must implement, in spec order.
func (r *Report) Owned() []string {
	var out []string
	for _, id := range r.Order {
		if c := r.Criteria[id]; c.Status != "n/a" && c.Status != "removed" {
			out = append(out, id)
		}
	}
	return out
}

// grade decides an owned criterion's status from its source tests and results.
//
// Results are matched to criteria by ID, not to individual tests by name, because
// reporters rename tests (describe prefixes, "()" suffixes, class names). Counting
// keeps that safe: every result for the ID must pass, and there must be at least as
// many passing results as source tests, so one passing test can't hide one that never ran.
func grade(tests []TestRef, results []Result) (status, detail string) {
	var pass, fail, skip []string
	for _, r := range results {
		switch r.Status {
		case "pass":
			pass = append(pass, r.Name)
		case "fail":
			fail = append(fail, r.Name)
		default:
			skip = append(skip, r.Name)
		}
	}
	switch {
	case len(fail) > 0:
		return "failing", strings.Join(fail, ", ")
	case len(skip) > 0:
		return "not-run", "skipped: " + strings.Join(skip, ", ")
	case len(pass) == 0:
		return "not-run", fmt.Sprintf("%d test(s) in source, no results", len(tests))
	case len(pass) < len(tests):
		return "not-run", fmt.Sprintf("%d test(s) in source (%s) but only %d passing result(s)",
			len(tests), names(tests), len(pass))
	}
	return "pass", ""
}

// CheckPlatform checks <root>/<platform>'s tests against the criteria it owns.
func CheckPlatform(s *Spec, platform string, resultFiles []string, iss *Issues) (*Report, error) {
	if _, ok := s.Config.Platform(platform); !ok {
		known := strings.Join(s.Config.Names(), ", ")
		if known == "" {
			known = "none yet"
		}
		return nil, fmt.Errorf("'%s' is not a platform in %s (%s); add it with `verity init-platform %s`", platform, ConfigFile, known, platform)
	}
	folder := filepath.Join(s.Root, platform)
	if st, err := os.Stat(folder); err != nil || !st.IsDir() {
		return nil, fmt.Errorf("no %s/ folder in %s", platform, s.Root)
	}
	tests, err := ScanTests(folder)
	if err != nil {
		return nil, err
	}
	var results []Result
	if len(resultFiles) > 0 {
		for _, f := range resultFiles {
			if _, err := os.Stat(f); os.IsNotExist(err) {
				iss.Warnf("results %s not found; treating it as no results (did the tests run?)", f)
			}
		}
		if results, err = LoadResults(resultFiles); err != nil {
			return nil, err
		}
	}

	byKey := map[idKey]*Criterion{}
	knownPrefix := map[string]bool{}
	for _, c := range s.Criteria {
		byKey[idKey{strings.ReplaceAll(c.Prefix, "-", ""), c.Num}] = c
	}
	for _, p := range s.Pages {
		if p.Prefix != "" {
			knownPrefix[strings.ReplaceAll(p.Prefix, "-", "")] = true
		}
	}
	isKnown := func(p string) bool { return knownPrefix[p] }

	// resolve maps an extracted key to a criterion, reporting orphans once per key.
	orphaned := map[idKey]bool{}
	resolve := func(k idKey, where, name string) *Criterion {
		c := byKey[k]
		if c != nil && !c.Removed() {
			return c
		}
		if orphaned[k] {
			return nil
		}
		orphaned[k] = true
		switch {
		case c == nil:
			iss.Errorf("orphan test %s '%s': no criterion %s%d in the spec", where, name, k.prefix, k.num)
		case c.Attrs["replaced_by"] != "":
			iss.Errorf("orphan test %s '%s': %s is removed, replaced by %s", where, name, c.ID, c.Attrs["replaced_by"])
		default:
			iss.Errorf("orphan test %s '%s': %s is removed", where, name, c.ID)
		}
		return nil
	}

	testsByID := map[string][]TestRef{}
	var srcNames, srcIDs []string // source tests that resolved to a criterion
	for _, t := range tests {
		prefix, num, ok := IDKey(t.Name)
		if !ok {
			continue
		}
		where := fmt.Sprintf("%s/%s:%d", platform, t.File, t.Line)
		if !knownPrefix[prefix] {
			if !s.Config.Ignored(prefix) {
				iss.Warnf("%s '%s' starts like a criterion ID (%s%d) but no page uses that prefix (add it to ignore_prefixes in %s if it isn't one)",
					where, t.Name, prefix, num, ConfigFile)
			}
			continue
		}
		if c := resolve(idKey{prefix, num}, where, t.Name); c != nil {
			testsByID[c.ID] = append(testsByID[c.ID], t)
			srcNames = append(srcNames, normalizeResultName(t.Name))
			srcIDs = append(srcIDs, c.ID)
		}
	}

	// Attribute each result to one criterion. First choice: the source test it came from,
	// so an ID that only appears in a describe title can't claim the result. Fallback: the
	// last ID in the name, with warnings, because the scanner missed that test.
	resultsByID := map[string][]Result{}
	for _, r := range results {
		if i, ok := matchSource(normalizeResultName(r.Name), srcNames); ok {
			resultsByID[srcIDs[i]] = append(resultsByID[srcIDs[i]], r)
			continue
		}
		keys := ResultIDKeys(r.Name, isKnown)
		if len(keys) == 0 {
			continue
		}
		k := keys[len(keys)-1]
		c := resolve(k, "(results)", r.Name)
		if c == nil {
			continue
		}
		if len(keys) > 1 {
			var ids []string
			for _, k := range keys {
				ids = append(ids, fmt.Sprintf("%s%d", k.prefix, k.num))
			}
			iss.Warnf("result '%s' names several criteria (%s); counted for %s, the last one. Use one ID per test", r.Name, strings.Join(ids, ", "), c.ID)
		}
		iss.Warnf("result '%s' for %s has no matching source test; the scanner may not recognize this test's format", r.Name, c.ID)
		resultsByID[c.ID] = append(resultsByID[c.ID], r)
	}

	rep := &Report{Platform: platform, Folder: platform, ResultsGiven: len(resultFiles) > 0, Criteria: map[string]*CriterionResult{}}
	for _, c := range s.Ordered() {
		ts, rs := testsByID[c.ID], resultsByID[c.ID]
		owned := s.Config.Owns(c, platform)
		var status string
		switch {
		case c.Removed():
			status = "removed"
		case !owned:
			status = "n/a"
			if len(ts) > 0 {
				iss.Warnf("%s is not owned by %s but has tests here: %s", c.ID, platform, names(ts))
			}
		case !rep.ResultsGiven && len(ts) == 0:
			status = "missing"
		case !rep.ResultsGiven:
			status = "covered"
		case len(ts) == 0 && len(rs) == 0:
			status = "missing"
		default:
			// Results with no source test (generated or table-driven tests) still count.
			var detail string
			status, detail = grade(ts, rs)
			switch status {
			case "failing":
				iss.Errorf("failing: %s – %s", c.ID, detail)
			case "not-run":
				iss.Errorf("not run: %s – %s", c.ID, detail)
			}
		}
		if owned && s.Config.IsPending(platform, c.ID) {
			// Pending covers only tests that don't exist yet. Failing and not-run stay errors.
			switch status {
			case "missing":
				status = "pending"
			case "pass":
				iss.Errorf("%s passes on %s; remove it from pending in %s (`verity pending prune`)", c.ID, platform, ConfigFile)
			case "covered":
				iss.Errorf("%s has a test on %s now; remove it from pending in %s (`verity pending prune`)", c.ID, platform, ConfigFile)
			}
		}
		if status == "missing" {
			iss.Errorf("missing test: %s (%s:%d) is owned by %s but no test name starts with it", c.ID, c.Page, c.Line, platform)
		}
		if ts == nil {
			ts = []TestRef{}
		}
		rep.Order = append(rep.Order, c.ID)
		rep.Criteria[c.ID] = &CriterionResult{
			Title: c.Text, Page: c.Page, Line: c.Line, Owners: c.Owners, Level: c.Attrs["level"],
			Note: c.Attrs[platform], Status: status, Tests: ts, Results: rs,
		}
	}
	return rep, nil
}

func names(ts []TestRef) string {
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = t.Name
	}
	return strings.Join(out, ", ")
}
