// Design: docs/plugin-development/metrics.md -- the one form of every metric of Ze
// Overview: metricform.go -- judges the tree and a commit
//
// report.go holds what `le arch metric-form` answers.

package archmetricform

import (
	"cmp"
	"maps"
	"slices"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Finding is one thing that the check refuses.
type Finding struct {
	File string `json:"file"`
	// Line is 0 for an entry of the small list, which its name finds.
	Line int `json:"line,omitempty"`
	// Name is the metric, or the expression of a name that cannot be read, or
	// the entry of the small list.
	Name string `json:"name"`
	// Message says what is wrong, why, and on its last line the fix.
	Message string `json:"message"`
}

// Findings is a row set.
type Findings []Finding

// refuse builds a finding from the operator error that words it.
func refuse(file string, line int, name string, refusal *opererr.Error) Finding {
	return Finding{File: file, Line: line, Name: name, Message: refusal.Error()}
}

func (f Findings) sort() {
	slices.SortFunc(f, func(a, b Finding) int {
		return cmp.Or(cmp.Compare(a.File, b.File), cmp.Compare(a.Line, b.Line), cmp.Compare(a.Name, b.Name))
	})
}

// Text renders each finding with its place, and nothing for no finding. The
// last line is a fix.
func (f Findings) Text() string {
	var tb textbuf.Buffer
	for position, one := range f {
		if position > 0 {
			tb.Str("\n\n")
		}
		tb.Str(one.File)
		if one.Line > 0 {
			tb.Byte(':').Int(int64(one.Line))
		}
		tb.Str(": ").Str(one.Message)
	}
	return tb.String()
}

// OldName is one row of the list, with the first registration of its name.
type OldName struct {
	Name  string `json:"name"`
	Child int    `json:"child"`
	// File and Line are empty when no code registers the name. The check
	// refuses that row.
	File string `json:"file,omitempty"`
	Line int    `json:"line,omitempty"`
}

// ChildRows is how many old names one child spec still has to convert.
type ChildRows struct {
	Child int `json:"child"`
	Rows  int `json:"rows"`
}

// PlaceCalls is one entry of the small list, with the calls that it accepts.
type PlaceCalls struct {
	Place  string `json:"place"`
	Reason string `json:"reason"`
	Calls  int    `json:"calls"`
}

// Report is the whole tree as the check reads it.
type Report struct {
	// Registrations counts the calls that register a metric by its whole name.
	// Placeholders are those of them whose name is empty.
	Registrations int          `json:"registrations"`
	Placeholders  int          `json:"placeholders"`
	Names         []OldName    `json:"names"`
	Children      []ChildRows  `json:"children"`
	Places        []PlaceCalls `json:"places"`
	Findings      Findings     `json:"findings"`
}

// Verdict is the answer of the check: what it refuses, and how much it read.
type Verdict struct {
	Registrations int      `json:"registrations"`
	OldNames      int      `json:"old-names"`
	Findings      Findings `json:"findings"`
}

func newReport(found []registration, rows map[string]row, registered map[string]registration, places []place, findings Findings) Report {
	report := Report{
		Registrations: len(found),
		Names:         make([]OldName, 0, len(rows)),
		Children:      []ChildRows{},
		Places:        make([]PlaceCalls, 0, len(places)),
		Findings:      findings,
	}
	for _, one := range found {
		if one.unread == "" && one.name == "" {
			report.Placeholders++
		}
	}
	waiting := map[int]int{}
	for name, one := range rows {
		waiting[one.child]++
		at := registered[name]
		report.Names = append(report.Names, OldName{Name: name, Child: one.child, File: at.file, Line: at.line})
	}
	slices.SortFunc(report.Names, func(a, b OldName) int {
		return cmp.Or(cmp.Compare(a.Child, b.Child), cmp.Compare(a.Name, b.Name))
	})
	for _, child := range slices.Sorted(maps.Keys(waiting)) {
		report.Children = append(report.Children, ChildRows{Child: child, Rows: waiting[child]})
	}
	for _, p := range places {
		calls := 0
		for _, one := range found {
			if one.unread != "" && p.holds(one) {
				calls++
			}
		}
		report.Places = append(report.Places, PlaceCalls{Place: p.String(), Reason: p.reason, Calls: calls})
	}
	return report
}

// verdict answers the part of the report that the check prints.
func (r Report) verdict() Verdict {
	return Verdict{Registrations: r.Registrations, OldNames: len(r.Names), Findings: r.Findings}
}

// Text renders the verdict for a person.
func (v Verdict) Text() string {
	var tb textbuf.Buffer
	tb.Str("metric-form: ").Int(int64(v.Registrations)).Str(" registration(s) in the old way, ").
		Int(int64(v.OldNames)).Str(" old name(s) in ").Str(listPath).Str(", ").
		Int(int64(len(v.Findings))).Str(" refused\n")
	if len(v.Findings) == 0 {
		return tb.Str("metric-form: OK\n").String()
	}
	return tb.Str(v.Findings.Text()).Byte('\n').String()
}

// Text renders the report for a person: each old name with its child and its
// place, then the counts.
func (r Report) Text() string {
	var tb textbuf.Buffer
	for _, one := range r.Names {
		tb.Str("child ").Int(int64(one.Child)).Str("  ").Str(one.Name).Str("  ")
		if one.File == "" {
			tb.Str("(registered nowhere)\n")
			continue
		}
		tb.Str(one.File).Byte(':').Int(int64(one.Line)).Byte('\n')
	}
	tb.Byte('\n')
	for _, one := range r.Children {
		tb.Str("child ").Int(int64(one.Child)).Str(" still has to convert ").Int(int64(one.Rows)).Str(" name(s)\n")
	}
	for _, one := range r.Places {
		tb.Str("names not read: ").Int(int64(one.Calls)).Str(" in ").Str(one.Place).Str(": ").Str(one.Reason).Byte('\n')
	}
	tb.Str("placeholders with an empty name: ").Int(int64(r.Placeholders)).Byte('\n')
	return tb.Str(r.verdict().Text()).String()
}
