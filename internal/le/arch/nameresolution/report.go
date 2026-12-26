// Design: docs/architecture/resolve.md -- the name-resolution source guard's answer
// Related: nameresolution.go -- the AST scanner producing these findings
// Related: allowlist.go -- reasoned exceptions for shipped and vendored code
//
// report.go holds what `le arch name-resolution` answers, apart from what
// produced it. The answer is the slice of findings directly so `| json`,
// `| count`, and `| match` operate on the rows, while bare invocation renders
// Text with the remedy.

package archnameresolution

import "github.com/ze-software/ze/internal/core/textbuf"

// Finding is one refused name-resolution, dialer, transport, listener, or
// /etc/resolv.conf site outside the allowlist.
type Finding struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Symbol string `json:"symbol"`
	Remedy string `json:"remedy"`
}

// Findings is the full answer of one check run, sorted by file, line, and symbol.
type Findings []Finding

// Text renders the findings for a person: the count, each site with its symbol
// and suggested replacement, and the allowlist location.
func (f Findings) Text() string {
	var tb textbuf.Buffer
	if len(f) == 0 {
		return tb.Str("name-resolution: OK\n").String()
	}

	tb.Str("name-resolution: ").Int(int64(len(f))).
		Str(" disallowed name-resolution site(s) outside the allowlist:\n")
	for _, finding := range f {
		tb.Str("  ").Str(finding.File).Byte(':').Int(int64(finding.Line)).
			Str(": ").Str(finding.Symbol).Str(" -> ").Str(finding.Remedy).Byte('\n')
	}
	tb.Byte('\n')
	tb.Str("Route every name lookup, dial, HTTP transport, and listener through internal/core/network\n")
	tb.Str("so Ze never reads /etc/resolv.conf. If a site genuinely cannot resolve through DNS,\n")
	tb.Str("add a reasoned entry to internal/le/arch/nameresolution/allowlist.go.\n")
	return tb.String()
}
