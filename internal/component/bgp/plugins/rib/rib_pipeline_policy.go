// Design: docs/architecture/plugin/rib-storage-design.md — read-only selection from retained candidates
// Related: filter_aspath/condition.go — the configured AS-path list evaluator
// Related: filter_community_match/condition.go — the configured community list evaluator

package rib

import (
	"encoding/binary"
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

func isInspectionPolicy(keyword string) bool {
	return keyword == filterCommunityList || keyword == filterASPathList
}

// inspectionListNamesListedMax bounds the configured list names a refusal of
// an unknown `| limit community-list` or `| limit as-path-list` name lists.
const inspectionListNamesListedMax = 16

// bindInspectionPolicies compiles each `| limit community-list` and
// `| limit as-path-list` stage against the configured policy lists. The
// dispatcher judged the value as a name (command.ValueKindName); a name no
// list of that type holds is refused here, listing the names that are held,
// because the RIB owns the configured lists and an unknown name must never
// answer no rows.
func (r *RIBManager) bindInspectionPolicies(scope string, stages []pipelineStage) error {
	definitions := r.inspectionPolicy.Load()
	var missingName, missingType string
	resolve := func(name, kind string) (map[string]any, error) {
		if definitions != nil {
			if cfg, ok := definitions.LookupData(kind, name); ok {
				return cfg, nil
			}
			if instance, ok := definitions.Lookup(name); ok && instance.Type == kind {
				return instance.Config, nil
			}
		}
		missingName, missingType = name, kind
		return nil, fmt.Errorf("policy has no %s named %q", kind, name)
	}
	for i := range stages {
		stage := &stages[i]
		if !isInspectionPolicy(stage.kind) {
			continue
		}
		if scope != scopeCandidates && scope != scopeReceived {
			return fmt.Errorf("%s requires the candidates or received route scope", stage.kind)
		}
		condKey := policy.FieldASPath.String()
		if stage.kind == filterCommunityList {
			condKey = "community-match"
		}
		missingName, missingType = "", ""
		match, err := policy.CompileWhen(policychain.MatchConditions,
			map[string]any{condKey: stage.arg}, resolve)
		if err != nil {
			if missingName != "" {
				var held []string
				if definitions != nil {
					held = definitions.NamesOf(missingType)
				}
				return unknownInspectionListRefusal(scope, stage.kind, missingType, missingName, held)
			}
			return fmt.Errorf("%s %q: %w", stage.kind, stage.arg, err)
		}
		if !match.Named() {
			return fmt.Errorf("%s inspection is unavailable in this build", stage.kind)
		}
		stage.policyMatch = match
	}
	return nil
}

// unknownInspectionListRefusal refuses a `| limit <key> <name>` whose name no
// configured list of listType holds. The why lists the held names, at most
// inspectionListNamesListedMax of them, and the fix repeats the line's scope
// with the first held name, or drops the filter when no list is configured.
func unknownInspectionListRefusal(scope, key, listType, wanted string, held []string) error {
	var problem, why, fix textbuf.Buffer
	problem.Str("no ").Str(listType).Str(" named ").Quoted(wanted)
	fix.Str("show bgp rib | ").Str(scope)
	if len(held) == 0 {
		why.Str("No ").Str(listType).Str(" is configured under policy.")
		return opererr.New(problem.String(), why.String(), fix.String())
	}
	why.Str("The configured ").Str(listType).Str(" names are ").
		Str(strings.Join(held[:min(len(held), inspectionListNamesListedMax)], ", "))
	if len(held) > inspectionListNamesListedMax {
		why.Str(", and ").Int(int64(len(held) - inspectionListNamesListedMax)).Str(" more")
	}
	why.Byte('.')
	fix.Str(" | limit ").Str(key).Byte(' ').Str(held[0])
	return opererr.New(problem.String(), why.String(), fix.String())
}

// inspectionRun owns the stages that retain route references, policy scratch,
// and the first policy read error for one walk.
type inspectionRun struct {
	view      policyview.View
	body      []byte
	canonical []byte
	err       error
	lasts     []*lastFilter
}

func (r *inspectionRun) apply(stage pipelineStage, upstream pipelineIterator) pipelineIterator {
	if stage.policyMatch != nil {
		return &inspectionFilter{upstream: upstream, stage: stage, run: r}
	}
	next := stage.apply(upstream)
	if last, holds := next.(*lastFilter); holds && stage.kind == filterLast {
		r.lasts = append(r.lasts, last)
	}
	return next
}

func (r *inspectionRun) release() {
	for _, last := range r.lasts {
		last.release()
	}
}

type inspectionFilter struct {
	upstream pipelineIterator
	stage    pipelineStage
	run      *inspectionRun
	count    int
}

func (f *inspectionFilter) Next() (RouteItem, bool) {
	for f.run.err == nil {
		item, ok := f.upstream.Next()
		if !ok {
			break
		}
		matches, err := f.run.matches(f.stage.policyMatch, item)
		if err != nil {
			f.run.err = fmt.Errorf("%s %q could not judge %s from %s: %w",
				f.stage.kind, f.stage.arg, item.Prefix, item.Peer, err)
			break
		}
		if matches {
			f.count++
			return item, true
		}
	}
	return RouteItem{}, false
}

func (f *inspectionFilter) Meta() PipelineMeta {
	return PipelineMeta{Count: f.count, Refusal: f.run.err}
}

func (r *inspectionRun) matches(match *policy.Match[policychain.MatchRoute], item RouteItem) (bool, error) {
	// The checks read attributes, so an UPDATE with empty withdrawn and NLRI
	// sections gives the existing policy view just the fields it needs.
	r.body = append(r.body[:0], 0, 0, 0, 0)
	if item.HasInEntry {
		r.body = reconstructWireAttrs(item.InEntry, r.body)
	} else if item.originBuild != nil {
		r.body = append(r.body, item.originBuild.Attributes...)
	}
	attrs := len(r.body) - 4
	if attrs > math.MaxUint16 {
		return false, fmt.Errorf("stored attribute length %d exceeds an UPDATE", attrs)
	}
	binary.BigEndian.PutUint16(r.body[2:4], uint16(attrs)) //nolint:gosec // bounded above
	body := r.body
	if build := item.originBuild; build != nil && build.ASPathKnown && !build.ASPathASN4 {
		size := wireu.CollapseAS4FamilySize(body)
		r.canonical = slices.Grow(r.canonical[:0], size)[:size]
		n, _, err := wireu.CollapseAS4Family(r.canonical, body, false)
		if err != nil {
			return false, err
		}
		if n != 0 {
			body = r.canonical[:n]
		}
	}
	r.view.Reset(wireu.NewWireUpdate(body, bgpctx.APIContextID), policyview.Session{})
	defer r.view.Clear()
	return match.Matches(&policychain.MatchRoute{View: &r.view})
}
