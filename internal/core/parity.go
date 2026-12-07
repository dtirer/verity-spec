package core

import (
	"fmt"
	"strings"
)

// Parity is the criterion × platform matrix.
type Parity struct {
	Platforms []string                     `json:"platforms"`
	Order     []string                     `json:"order"`
	Titles    map[string]string            `json:"titles"`
	Cells     map[string]map[string]string `json:"cells"` // criterion -> platform -> status
	Summary   map[string]ParitySummary     `json:"summary"`
}

type ParitySummary struct {
	Owned   int  `json:"owned"`
	Pass    int  `json:"pass"`    // pass, or covered when no results were given
	Pending int  `json:"pending"` // allowed to be missing for now (verity.json pending)
	Gaps    int  `json:"gaps"`    // missing, failing, not-run: these fail verity check
	Folder  bool `json:"folder"`
	Ready   bool `json:"ready"` // at parity: no gaps and nothing pending
}

// BuildParity merges platform reports. A nil report means the platform has no folder yet.
func BuildParity(s *Spec, platforms []string, reports map[string]*Report) *Parity {
	p := &Parity{Platforms: platforms, Titles: map[string]string{}, Cells: map[string]map[string]string{}, Summary: map[string]ParitySummary{}}
	for _, c := range s.Ordered() {
		if c.Removed() {
			continue
		}
		p.Order = append(p.Order, c.ID)
		p.Titles[c.ID] = c.Text
		p.Cells[c.ID] = map[string]string{}
		for _, pl := range platforms {
			status := "no folder"
			if r := reports[pl]; r != nil {
				status = r.Criteria[c.ID].Status
			}
			p.Cells[c.ID][pl] = status
		}
	}
	for _, pl := range platforms {
		var sum ParitySummary
		for _, id := range p.Order {
			switch p.Cells[id][pl] {
			case "pass", "covered":
				sum.Owned++
				sum.Pass++
			case "pending":
				sum.Owned++
				sum.Pending++
			case "missing", "failing", "not-run":
				sum.Owned++
				sum.Gaps++
			}
		}
		sum.Folder = reports[pl] != nil
		sum.Ready = sum.Folder && sum.Gaps == 0 && sum.Pending == 0
		p.Summary[pl] = sum
	}
	return p
}

var symbols = map[string]string{
	"pass": "✅ pass", "failing": "❌ failing", "not-run": "❌ not run", "missing": "⚠️ missing", "pending": "⏳ pending",
	"covered": "☑️ covered", "n/a": "· n/a", "no folder": "– no folder",
}

// Markdown renders the matrix as a GitHub-flavored table.
func (p *Parity) Markdown() string {
	var b strings.Builder
	b.WriteString("# Parity matrix\n\n| Criterion | " + strings.Join(p.Platforms, " | ") + " |\n|---|")
	b.WriteString(strings.Repeat("---|", len(p.Platforms)) + "\n")
	for _, id := range p.Order {
		title := strings.ReplaceAll(p.Titles[id], "|", `\|`)
		if r := []rune(title); len(r) > 60 {
			title = string(r[:57]) + "..."
		}
		cells := make([]string, len(p.Platforms))
		for i, pl := range p.Platforms {
			cells[i] = symbols[p.Cells[id][pl]]
		}
		fmt.Fprintf(&b, "| **%s** %s | %s |\n", id, title, strings.Join(cells, " | "))
	}
	totals := make([]string, len(p.Platforms))
	for i, pl := range p.Platforms {
		s := p.Summary[pl]
		switch {
		case !s.Folder:
			totals[i] = "–"
		default:
			t := fmt.Sprintf("%d/%d", s.Pass, s.Owned)
			if s.Pending > 0 {
				t += fmt.Sprintf(", %d pending", s.Pending)
			}
			if s.Gaps > 0 {
				t += fmt.Sprintf(", %d gap(s)", s.Gaps)
			}
			totals[i] = t
		}
	}
	fmt.Fprintf(&b, "| **At parity (pass/owned)** | %s |\n", strings.Join(totals, " | "))
	return b.String()
}
