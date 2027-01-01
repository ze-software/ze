// Design: docs/architecture/module-tiers.md -- the answers of the exposed-surface gate
// Related: exposedsurface.go -- the scan that produces the findings

package archexposedsurface

import (
	"cmp"
	"slices"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// Finding is one disagreement between the source and the declared list. A
// finding about an entry itself names entries.go, and the entry as Func.
type Finding struct {
	File    string `json:"file"`
	Line    int    `json:"line,omitempty"`
	Func    string `json:"function"`
	Problem string `json:"problem"`
}

// Findings is the answer of one check.
type Findings []Finding

func (f Findings) sort() {
	slices.SortFunc(f, func(a, b Finding) int {
		return cmp.Or(
			cmp.Compare(a.File, b.File),
			cmp.Compare(a.Line, b.Line),
			cmp.Compare(a.Func, b.Func),
			cmp.Compare(a.Problem, b.Problem),
		)
	})
}

// Text renders each finding, then what to do about one.
func (f Findings) Text() string {
	var tb textbuf.Buffer
	if len(f) == 0 {
		return tb.Str("exposed-surface: OK\n").String()
	}
	tb.Str("exposed-surface: ").Int(int64(len(f))).Str(" problem(s):\n")
	for _, finding := range f {
		tb.Str("  ").Str(finding.File)
		if finding.Line > 0 {
			tb.Byte(':').Int(int64(finding.Line))
		}
		tb.Str(": ").Str(finding.Func).Byte(' ').Str(finding.Problem).Byte('\n')
	}
	tb.Str("\nA stranger can send bytes to each place that reads the network. Declare it in\n")
	tb.Str(entriesFile).Str(": an entry with its limits and its fuzz target,\n")
	tb.Str("or an exemption that says why no stranger's bytes reach it.\n")
	return tb.String()
}

// Surface is the answer of `le arch exposed-surface list`.
type Surface []Entry

// Text renders each entry with its fields.
func (s Surface) Text() string {
	var tb textbuf.Buffer
	for index := range s {
		entry := &s[index]
		tb.Str(entry.Name).Byte('\n')
		for _, site := range entry.Sites {
			tb.Str("  reads      ").Str(site.File).Str(" (").Str(site.Func).Str(")\n")
		}
		tb.Str("  transport  ").Str(entry.Transport).Byte('\n')
		tb.Str("  default    ").Str(entry.Default).Byte('\n')
		tb.Str("  trust      ").Str(entry.Trust).Byte('\n')
		tb.Str("  state      ").Str(entry.State).Byte('\n')
		tb.Str("  work       ").Str(entry.Work).Byte('\n')
		tb.Str("  limit      ").Str(entry.Limit).Byte('\n')
		for _, target := range entry.Fuzz {
			tb.Str("  fuzz       ").Str(target).Byte('\n')
		}
		if len(entry.Fuzz) == 0 {
			tb.Str("  no fuzz    ").Str(entry.NoFuzz).Byte('\n')
		}
	}
	return tb.String()
}
