// Design: docs/architecture/le-tooling.md -- the listener default check
// Overview: portdefaults.go -- the check that produces this answer
//
// report.go holds what `le config ports check` ANSWERS, apart from what
// produced it.
//
// The answer is the finding list plus the count of services it judged, which is
// structured data: `| json` feeds a script, `| match no-refine-default` keeps
// one reason. The report also renders ITSELF (Text), because the gate's page is
// what a person reads here (internal/le/le/root, Prose).

package configports

import "github.com/ze-software/ze/internal/core/textbuf"

// Reason codes (stable, machine-readable). They are what `| match` selects on.
const (
	// ReasonNoDefault: the schema resolves no default for the leaf, and no
	// exemption says why.
	ReasonNoDefault = "no-refine-default"
	// ReasonInvalidEndpoint: the leaf has a default the service cannot bind.
	ReasonInvalidEndpoint = "invalid-endpoint"
	// ReasonStaleExemption: an exemption excuses no missing default.
	ReasonStaleExemption = "stale-exemption"
	// ReasonUnreasoned: an exemption gives no reason, so it excuses nothing.
	ReasonUnreasoned = "exemption-without-reason"
)

// Drift is one listener leaf whose default is missing or unusable, or one
// exemption that must go, and it is one ROW of the answer.
type Drift struct {
	Service string `json:"service"`
	Leaf    string `json:"leaf"`
	// YANGIP and YANGPort are the two defaults the schema resolves for the
	// service. An absent address is "". An absent port, and one that is no
	// number, is -1; Detail quotes the text of an unusable default.
	YANGIP   string `json:"yang-ip"`
	YANGPort int    `json:"yang-port"`
	// Path is the config path of the service's list, and File the source file
	// of an exemption. A row carries the one that says where to look.
	Path   string `json:"path,omitempty"`
	File   string `json:"file,omitempty"`
	Reason string `json:"reason"`
	// Detail says what is wrong and what to change.
	Detail string `json:"detail"`
}

// Result is the whole answer of one run.
//
// Drifts is the only row set in it, and Checked is how many services were
// judged.
type Result struct {
	Drifts  []Drift `json:"drifts"`
	Checked int     `json:"services-checked"`
	Valid   bool    `json:"valid"`
}

// Text renders the result for a person: the heading, the count, then the
// finding list or the verdict. It ends in a newline.
func (r Result) Text() string {
	var tb textbuf.Buffer
	tb.Str("# Listener Port-Default Gate\n\n")
	tb.Str("Services checked: ").Int(int64(r.Checked)).Str("\n\n")

	if len(r.Drifts) == 0 {
		tb.Str("port-defaults: OK\n")
		return tb.String()
	}

	tb.Str("## Drift (").Int(int64(len(r.Drifts))).Str(")\n\n")
	for _, drift := range r.Drifts {
		tb.Str("  [").Str(drift.Reason).Str("] service=").Str(drift.Service).
			Str(" leaf=").Str(drift.Leaf).
			Str(" yang-ip=").Str(drift.YANGIP).
			Str(" yang-port=").Int(int64(drift.YANGPort)).
			Byte(' ').Str(drift.Path).Str(drift.File).
			Str(": ").Str(drift.Detail).Byte('\n')
	}
	tb.Str("\nport-defaults: FAILED\n")
	return tb.String()
}
