// Design: docs/architecture/plugin/rib-storage-design.md -- shared RIB inspection list filters
// Related: selection.go -- cross-plugin selection query client for request bgp rib query-selected

// Package ribinspect holds the configured-list inspection filters
// (`community-list` and `as-path-list`) and the `request bgp rib query-selected`
// batching client and wire types shared by bgp-rib and bgp-adj-rib-in without
// either plugin importing the other.
package ribinspect

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/policy"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The `| limit` key names for configured policy-list inspection filters.
const (
	FilterCommunityList = "community-list"
	FilterASPathList    = "as-path-list"
)

// ListNamesListedMax bounds the configured list names a refusal of an unknown
// `| limit community-list` or `| limit as-path-list` name lists.
const ListNamesListedMax = 16

// conditionCommunityMatch is the policy condition key for a community-list
// match registered by bgp-filter-community-match.
const conditionCommunityMatch = "community-match"

// ListKind identifies which configured policy list type an inspection filter
// evaluates. Zero is Unspecified and is never a valid list kind.
type ListKind uint8

const (
	// ListKindUnspecified is the invalid zero value.
	ListKindUnspecified ListKind = iota
	// ListKindCommunity evaluates a configured community-match list (`| limit community-list`).
	ListKindCommunity
	// ListKindASPath evaluates a configured as-path-list (`| limit as-path-list`).
	ListKindASPath
)

// ParseListKind parses a `| limit` key ("community-list" or "as-path-list")
// into its typed ListKind. Unknown keys return ListKindUnspecified, false.
func ParseListKind(key string) (ListKind, bool) {
	switch key {
	case FilterCommunityList:
		return ListKindCommunity, true
	case FilterASPathList:
		return ListKindASPath, true
	default:
		return ListKindUnspecified, false
	}
}

// IsInspectionListFilter reports whether key names a configured-list
// inspection filter ("community-list" or "as-path-list").
func IsInspectionListFilter(key string) bool {
	_, ok := ParseListKind(key)
	return ok
}

// limitKey returns the `| limit` key name for k, or "" for invalid values.
func (k ListKind) limitKey() string {
	switch k {
	case ListKindCommunity:
		return FilterCommunityList
	case ListKindASPath:
		return FilterASPathList
	case ListKindUnspecified:
		return ""
	default:
		return ""
	}
}

// conditionKey returns the policy match-condition key for k, or "" for invalid
// values.
func (k ListKind) conditionKey() string {
	switch k {
	case ListKindCommunity:
		return conditionCommunityMatch
	case ListKindASPath:
		return policy.FieldASPath.String()
	case ListKindUnspecified:
		return ""
	default:
		return ""
	}
}

// ListFilter is a validated, compiled `| limit community-list` or
// `| limit as-path-list` inspection filter. Only CompileListFilter constructs
// one, so every non-nil ListFilter holds a compiled named policy match.
// Safe for concurrent use across independent Evaluators.
type ListFilter struct {
	kind  ListKind
	name  string
	match *policy.Match[policychain.MatchRoute]
}

// Kind returns the filter's ListKind.
func (f *ListFilter) Kind() ListKind { return f.kind }

// Name returns the configured list name the filter matches against.
func (f *ListFilter) Name() string { return f.name }

// Key returns the `| limit` key name ("community-list" or "as-path-list").
func (f *ListFilter) Key() string { return f.kind.limitKey() }

// CompileListFilter compiles a named `community-list` or `as-path-list` filter
// against definitions (which may be nil when no policy section is configured).
//
// When no list of the requested type holds name, CompileListFilter returns an
// *opererr.Error naming the problem, listing the configured names held (up to
// ListNamesListedMax), and giving a living `ze show rib bgp` fix with
// `| limit` placed before view (when view is non-empty).
func CompileListFilter(definitions *policy.Registry, kind ListKind, name, view string) (*ListFilter, error) {
	condKey := kind.conditionKey()
	if condKey == "" {
		return nil, fmt.Errorf("unsupported inspection list kind %d", kind)
	}
	var missingName, missingType string
	resolve := func(refName, listType string) (map[string]any, error) {
		if definitions != nil {
			if cfg, ok := definitions.LookupData(listType, refName); ok {
				return cfg, nil
			}
			if instance, ok := definitions.Lookup(refName); ok {
				if instance.Type == listType {
					return instance.Config, nil
				}
			}
		}
		missingName, missingType = refName, listType
		return nil, fmt.Errorf("policy has no %s named %q", listType, refName)
	}
	match, err := policy.CompileWhen(policychain.MatchConditions,
		map[string]any{condKey: name}, resolve)
	if err != nil {
		if missingName != "" {
			var held []string
			if definitions != nil {
				held = definitions.NamesOf(missingType)
			}
			return nil, unknownListRefusal(view, kind, missingType, missingName, held)
		}
		return nil, fmt.Errorf("%s %q: %w", kind.limitKey(), name, err)
	}
	if !match.Named() {
		return nil, fmt.Errorf("%s inspection is unavailable in this build", kind.limitKey())
	}
	return &ListFilter{
		kind:  kind,
		name:  name,
		match: match,
	}, nil
}

// unknownListRefusal builds the operator error refusing a `| limit <key> <name>`
// whose name no configured policy list of listType holds. The why lists up to
// ListNamesListedMax held names, and the fix places `| limit <key> <held[0]>`
// before view (or omits the limit when no list of that type is configured).
func unknownListRefusal(view string, kind ListKind, listType, wanted string, held []string) error {
	var problem, why, fix textbuf.Buffer
	problem.Str("no ").Str(listType).Str(" named ").Quoted(wanted)
	fix.Str("ze show rib bgp")
	if len(held) == 0 {
		why.Str("No ").Str(listType).Str(" is configured under policy.")
		if view != "" {
			fix.Str(" | ").Str(view)
		}
		return opererr.New(problem.String(), why.String(), fix.String())
	}
	shown := min(len(held), ListNamesListedMax)
	why.Str("The configured ").Str(listType).Str(" names are ").
		Str(strings.Join(held[:shown], ", "))
	if len(held) > ListNamesListedMax {
		why.Str(", and ").Int(int64(len(held) - ListNamesListedMax)).Str(" more")
	}
	why.Byte('.')
	fix.Str(" | limit ").Str(kind.limitKey()).Byte(' ').Str(held[0])
	if view != "" {
		fix.Str(" | ").Str(view)
	}
	return opererr.New(problem.String(), why.String(), fix.String())
}

// Evaluator evaluates compiled ListFilters against wire-encoded BGP path
// attributes, reusing its UPDATE framing buffer, AS4 canonicalization buffer,
// and policyview.View across calls.
// NOT safe for concurrent use: each walk holds its own Evaluator.
type Evaluator struct {
	view      policyview.View
	body      []byte
	canonical []byte
}

// MatchesWireAttrs reports whether wireAttrs (a wire-encoded BGP path
// attributes block without UPDATE header or NLRI) satisfies filter. Set asn2
// to true when wireAttrs uses 2-byte ASNs in AS_PATH so AS4 reconciliation
// runs before policyview reads it.
func (e *Evaluator) MatchesWireAttrs(filter *ListFilter, wireAttrs []byte, asn2 bool) (bool, error) {
	if filter == nil {
		return false, errors.New("inspection list filter is nil")
	}
	if filter.match == nil {
		return false, errors.New("inspection list filter is uncompiled")
	}
	// The checks read attributes, so an UPDATE with empty withdrawn and NLRI
	// sections gives policyview just the fields it needs.
	e.body = append(append(e.body[:0], 0, 0, 0, 0), wireAttrs...)
	return e.matchesFramedBody(filter, asn2)
}

// WireAttrBuf resets Evaluator's scratch buffer to the 4-byte empty UPDATE
// header and returns it so the caller can append wire path attributes directly
// before calling MatchesFramedBody, avoiding both an intermediate copy and a
// per-route closure allocation.
//
// Callers MUST pass the slice returned by appending to WireAttrBuf back to
// MatchesFramedBody on the same Evaluator so grown capacity is retained.
func (e *Evaluator) WireAttrBuf() []byte {
	e.body = append(e.body[:0], 0, 0, 0, 0)
	return e.body
}

// MatchesFramedBody reports whether framedBody (obtained from WireAttrBuf with
// wire-encoded BGP path attributes appended after the 4-byte UPDATE header)
// satisfies filter. It retains framedBody on e so capacity is reused across
// calls.
func (e *Evaluator) MatchesFramedBody(filter *ListFilter, framedBody []byte, asn2 bool) (bool, error) {
	if filter == nil {
		return false, errors.New("inspection list filter is nil")
	}
	if filter.match == nil {
		return false, errors.New("inspection list filter is uncompiled")
	}
	if len(framedBody) < 4 {
		return false, errors.New("framed attribute buffer is shorter than 4-byte UPDATE header")
	}
	e.body = framedBody
	return e.matchesFramedBody(filter, asn2)
}

// matchesFramedBody finishes framing e.body (which begins with a 4-byte header
// followed by path attributes), canonicalizes 2-byte AS_PATH when asn2 is true,
// and evaluates filter.match against policyview.View.
func (e *Evaluator) matchesFramedBody(filter *ListFilter, asn2 bool) (bool, error) {
	attrs := len(e.body) - 4
	if attrs > math.MaxUint16 {
		return false, fmt.Errorf("stored attribute length %d exceeds an UPDATE", attrs)
	}
	binary.BigEndian.PutUint16(e.body[2:4], uint16(attrs)) //nolint:gosec // bounded above
	body := e.body
	if asn2 {
		size := wireu.CollapseAS4FamilySize(body)
		e.canonical = slices.Grow(e.canonical[:0], size)[:size]
		n, _, err := wireu.CollapseAS4Family(e.canonical, body, false)
		if err != nil {
			return false, err
		}
		if n != 0 {
			body = e.canonical[:n]
		}
	}
	e.view.Reset(wireu.NewWireUpdate(body, bgpctx.APIContextID), policyview.Session{})
	defer e.view.Clear()
	return filter.match.Matches(&policychain.MatchRoute{View: &e.view})
}
