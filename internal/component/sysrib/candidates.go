// Design: docs/guide/route-policy.md -- show rib candidates, the hidden paths and the chain that hid each
// Related: register.go -- dispatches the command and declares it
// Related: route_view_worker_operations.go -- routeViewClient.Candidates, which reads the selector with candidatesPrefix
// Related: route_view_candidates.go -- readCandidates, the daemon scan that renders each prefix with candidateEntryOf
// Related: sysrib.go -- showRIB, the selected routes this command complements

package sysrib

import (
	"errors"
	"net/netip"
	"strings"

	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// `show rib candidates` narrows to one prefix with `| limit prefix <prefix>`
// (docs/architecture/cli/output-and-pipes.md: the path names the subject and
// stops; narrowing is a pipe).
const (
	cmdShowRIBCandidates   = "show rib candidates"
	pipeOpLimit            = "limit"
	candidatesLimitPrefix  = "prefix"
	candidatesLimitExample = "show rib candidates | limit prefix 10.0.0.0/24"
)

// candidatePath is one path a protocol offered for a prefix: selected,
// standing by, or hidden by an import chain.
type candidatePath struct {
	Source    string     `json:"source"`
	Instance  uint32     `json:"instance"`
	NextHop   netip.Addr `json:"next-hop,omitzero"`
	Interface string     `json:"interface,omitempty"`
	Distance  uint8      `json:"distance"`
	Metric    uint32     `json:"metric"`
	// Tag is present only when the producer states one (HasTag): zero is a
	// real tag, so the absent case is a nil pointer, not 0.
	Tag       *uint32 `json:"tag,omitempty"`
	Level     uint8   `json:"level,omitempty"`
	RouteType string  `json:"route-type,omitempty"`
	Selected  bool    `json:"selected"`
	Hidden    bool    `json:"hidden"`
	// HiddenBy is "source" or "central"; Chain is the attachment whose chain
	// hid the path ("isis import", "rib import"). Both are omitted for a path
	// no chain hid.
	HiddenBy string `json:"hidden-by,omitempty"`
	Chain    string `json:"chain,omitempty"`
}

// candidateEntry is one prefix and every path offered for it.
type candidateEntry struct {
	Prefix netip.Prefix    `json:"prefix"`
	Family family.Family   `json:"family"`
	Paths  []candidatePath `json:"paths"`
}

// candidatesPrefix reads the optional `| limit prefix <prefix>` narrowing of
// `show rib candidates`, before routeViewClient.Candidates sends anything to
// the daemon. No limit lists every prefix, and any other limit key is refused
// by name. A word typed after the command never reaches here: the dispatcher
// rewrites one prefix into `| limit prefix` (the command's default selector),
// answers the retired `prefix <prefix>` selector with its fix, and refuses any
// other word; it also judges the prefix by its network-prefix kind.
func candidatesPrefix(pipes []sdk.PipeOperation) (netip.Prefix, bool, error) {
	var prefix netip.Prefix
	var filtered bool
	for _, op := range pipes {
		if !strings.EqualFold(op.Name, pipeOpLimit) {
			continue
		}
		if len(op.Args) != 2 {
			return netip.Prefix{}, false, errors.New("show rib candidates: `| limit prefix` takes exactly one prefix, as in `" + candidatesLimitExample + "`")
		}
		if !strings.EqualFold(op.Args[0], candidatesLimitPrefix) {
			var tb textbuf.Buffer
			tb.Str("show rib candidates: unknown limit key ").Str(op.Args[0]).
				Str("; the only key is prefix, as in `").Str(candidatesLimitExample).Str("`")
			return netip.Prefix{}, false, errors.New(tb.String())
		}
		if filtered {
			return netip.Prefix{}, false, errors.New("show rib candidates: `| limit prefix` takes exactly one prefix, as in `" + candidatesLimitExample + "`")
		}
		// The network-prefix kind accepted the value and answered the masked
		// prefix, so a parse that fails here is a Ze defect, not an operator's.
		p, err := netip.ParsePrefix(op.Args[1])
		if err != nil {
			var tb textbuf.Buffer
			tb.Str("show rib candidates: the network-prefix kind accepted ").Str(op.Args[1]).
				Str(", which netip.ParsePrefix refuses: ").Err(err)
			return netip.Prefix{}, false, errors.New(tb.String())
		}
		prefix, filtered = p.Masked(), true
	}
	return prefix, filtered, nil
}

// candidatesPipeDecls declares the `| limit prefix` narrowing of
// `show rib candidates`, its key typed network-prefix. It has two readers and
// MUST stay one function: init() puts it on the registry.Registration, and the
// runner sends it at Stage 1.
func candidatesPipeDecls() []sdk.PipeDecl {
	return []sdk.PipeDecl{{
		Command:     cmdShowRIBCandidates,
		Name:        pipeOpLimit,
		Description: "Narrow the candidate paths to one prefix",
		Argument:    "text",
		Keys:        []string{candidatesLimitPrefix},
		KeyValues:   []rpc.KeyValueDecl{{Key: candidatesLimitPrefix, Kind: valueKindNetworkPrefix}},
	}}
}

// candidatesRetiredSpellings declares the retired `prefix <prefix>` selector
// of `show rib candidates`, which the default key would otherwise read as a
// malformed prefix: a prefix its kind accepts is filled into the fix, and any
// other word, or none, gets usage text and is never copied.
func candidatesRetiredSpellings() []rpc.RetiredSpellingDecl {
	const why = "the prefix selector was retired; show rib candidates narrows to one prefix with | limit prefix"
	return []rpc.RetiredSpellingDecl{
		{Pattern: "prefix <prefix>", Why: why, Replacement: "show rib candidates | limit prefix <prefix>"},
		{Pattern: "prefix *", Why: why, Replacement: "show rib candidates | limit prefix <pfx>"},
		{Pattern: "prefix", Why: why, Replacement: "show rib candidates | limit prefix <pfx>"},
	}
}

// candidateEntryOf renders one PathGroup: every Loc-RIB path for the prefix,
// hidden ones included. A hidden path is stored in the Loc-RIB but never
// selected, so `show rib` cannot show it. The chain is read from the path
// (HiddenBy, written by the gate when it hid the path), so the answer is the
// verdict the RIB acted on, not a fresh evaluation that a reload in flight
// could change. readCandidates calls it for each prefix it scans.
func candidateEntryOf(fam family.Family, prefix netip.Prefix, g *locrib.PathGroup) candidateEntry {
	e := candidateEntry{Prefix: prefix, Family: fam, Paths: make([]candidatePath, 0, len(g.Paths))}
	for i := range g.Paths {
		e.Paths = append(e.Paths, candidatePathOf(&g.Paths[i], i == g.Best))
	}
	return e
}

// candidatePathOf renders one path.
func candidatePathOf(p *locrib.Path, selected bool) candidatePath {
	c := candidatePath{
		Source:    redistevents.ProtocolName(p.Source),
		Instance:  p.Instance,
		NextHop:   p.NextHop,
		Interface: p.Interface,
		Distance:  p.AdminDistance,
		Metric:    p.Metric,
		Level:     uint8(p.Level),
		Selected:  selected,
		Hidden:    p.Hidden,
	}
	if p.HasTag {
		tag := p.Tag
		c.Tag = &tag
	}
	if name, ok := policy.RouteTypeName(p.OSPFRouteType); ok {
		c.RouteType = name
	}
	if p.HiddenBy != ribpolicy.ChainRoleUnspecified {
		c.HiddenBy = p.HiddenBy.String()
		if chain, ok := policy.ImportAttachment(p.Source, p.HiddenBy); ok {
			c.Chain = chain
		}
	}
	return c
}
