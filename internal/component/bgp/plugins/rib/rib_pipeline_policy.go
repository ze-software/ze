// Design: docs/architecture/plugin/rib-storage-design.md — read-only selection from retained candidates
// Related: ../../ribinspect/list_filter.go — shared community-list and as-path-list inspection filters

package rib

import (
	"fmt"

	"github.com/ze-software/ze/internal/component/bgp/ribinspect"
)

func isInspectionPolicy(keyword string) bool {
	return ribinspect.IsInspectionListFilter(keyword)
}

// bindInspectionPolicies compiles each `| limit community-list` and
// `| limit as-path-list` stage against the configured policy lists through the
// shared ribinspect compiler. An unknown list name is refused with the held
// names and a living `ze show rib bgp` fix.
func (r *RIBManager) bindInspectionPolicies(scope string, stages []pipelineStage) error {
	definitions := r.inspectionPolicy.Load()
	for i := range stages {
		stage := &stages[i]
		kind, ok := ribinspect.ParseListKind(stage.kind)
		if !ok {
			continue
		}
		if scope != scopeCandidates && scope != scopeReceived {
			return fmt.Errorf("%s requires the candidates or received route scope", stage.kind)
		}
		compiled, err := ribinspect.CompileListFilter(definitions, kind, stage.arg, scope)
		if err != nil {
			return err
		}
		stage.policyMatch = compiled
	}
	return nil
}

// inspectionRun owns the stages that retain route references (`| last`,
// `| limit rpki`), the shared ribinspect policy evaluator scratch, and the
// first filter read error for one walk.
type inspectionRun struct {
	eval  ribinspect.Evaluator
	err   error
	lasts []*lastFilter
	rpkis []*rpkiFilter
}

// apply wraps upstream in stage and registers any reference-retaining filter
// (`| last`, `| limit rpki`) on r. Callers MUST call release on every exit path
// after calling apply so retained pool references are returned.
func (r *inspectionRun) apply(stage pipelineStage, upstream pipelineIterator) pipelineIterator {
	if stage.policyMatch != nil {
		return &inspectionFilter{upstream: upstream, stage: stage, run: r}
	}
	if stage.kind == filterRPKI {
		f := &rpkiFilter{
			upstream: upstream,
			want:     stage.rpkiState,
			retryFix: stage.rpkiRetryFix,
			run:      r,
		}
		r.rpkis = append(r.rpkis, f)
		return f
	}
	next := stage.apply(upstream)
	if last, holds := next.(*lastFilter); holds && stage.kind == filterLast {
		r.lasts = append(r.lasts, last)
	}
	return next
}

// release returns every pool reference held by stages registered via apply.
// Callers MUST call release on every exit path after calling apply.
func (r *inspectionRun) release() {
	for _, last := range r.lasts {
		last.release()
	}
	for _, rpki := range r.rpkis {
		rpki.release()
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
		matches, err := f.run.matches(f.stage.policyMatch, &item)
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

func (r *inspectionRun) matches(filter *ribinspect.ListFilter, item *RouteItem) (bool, error) {
	if item.HasInEntry {
		body := reconstructWireAttrs(item.InEntry, r.eval.WireAttrBuf())
		return r.eval.MatchesFramedBody(filter, body, false)
	}
	if item.originBuild != nil {
		asn2 := item.originBuild.ASPathKnown && !item.originBuild.ASPathASN4
		return r.eval.MatchesWireAttrs(filter, item.originBuild.Attributes, asn2)
	}
	return r.eval.MatchesWireAttrs(filter, nil, false)
}
