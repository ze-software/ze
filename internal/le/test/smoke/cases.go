// Design: docs/architecture/testing/smoke-run.md -- plugins run concurrently, the two modes of one plugin in turn
// Related: actions.go -- RunSmoke hands the prechecked plugins to runPluginCases
// Related: runner.go -- executeLiveCase widens its bounds by CaseOptions.Headroom
package testsmoke

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/test/runner"
)

// caseWorkers answers how many plugins a run holds at once: the parallel
// runner's own default, and never more than there are plugins to run.
func caseWorkers(runnable int) int {
	return min(runner.DefaultParallelConcurrent, runnable)
}

// caseHeadroom answers the factor a case's bounds take when workers cases share
// the host, which is the one every functional suite applies.
func caseHeadroom(workers int) int {
	if workers > 1 {
		return runner.ParallelTimeoutHeadroom
	}
	return 1
}

// widen applies the run's headroom to one authored bound. The hold window is
// not a bound: it is how long the daemon is observed, so it is never widened.
func (o *CaseOptions) widen(bound time.Duration) time.Duration {
	return bound * time.Duration(max(1, o.Headroom))
}

// concurrencyEnv answers what a concurrent run tells every process of a case:
// the factor for the deadlines a child sets itself, and the plugin startup stall
// window, whose 5s product default a loaded host outlasts. A serial run tells
// them nothing and keeps the product's own values.
func concurrencyEnv(opts *CaseOptions, caseBudget time.Duration) []string {
	if opts.Headroom <= 1 {
		return nil
	}
	var factor textbuf.Buffer
	factor.Str(strings.ReplaceAll(runner.ParallelFactorEnv, ".", "_")).Byte('=').Int(int64(opts.Headroom))
	return []string{factor.String(), runner.PluginStageStallEntry(caseBudget, opts.Headroom)}
}

// runPluginCases runs every runnable plugin in both process modes, workers
// plugins at a time, and answers the results in the order of prechecked.
//
// One worker holds a plugin for both its modes, so the two never run together:
// they share the plugin's own fixed ports and host state, and no other plugin's
// fixture does. Each worker lives until the queue closes, which is before this
// function returns.
func runPluginCases(
	ctx context.Context,
	prechecked []precheckedPlugin,
	workers int,
	run func(context.Context, CaseSpec) CaseResult,
) []CaseResult {
	results := make([][]CaseResult, len(prechecked))
	queue := make(chan int)
	var pool sync.WaitGroup
	for range workers {
		pool.Go(func() {
			for index := range queue {
				for _, mode := range []string{ProcessModeInternal, ProcessModeExternal} {
					results[index] = append(results[index], run(ctx, CaseSpec{
						Plugin:      prechecked[index].entry,
						ProcessMode: mode,
					}))
				}
			}
		})
	}
	for index := range prechecked {
		if prechecked[index].runnable {
			queue <- index
			continue
		}
		if prechecked[index].preResult != nil {
			results[index] = []CaseResult{*prechecked[index].preResult}
		}
	}
	close(queue)
	pool.Wait()
	return slices.Concat(results...)
}

// notRunResult answers result as a case the run never started, because it was
// stopped first. It carries no verdict: nothing was judged about the plugin.
func notRunResult(result CaseResult, stopped error) CaseResult {
	var reason textbuf.Buffer
	result.Status = CaseNotRun
	result.SkipReason = reason.Str("the run was stopped before this case started: ").Err(stopped).String()
	return result
}

// blameStoppedRun names the stop of the run ahead of the detail of a case that
// was running when ctx ended. The verdict stays a failure, because a crash the
// case already recorded is real, but the stop may be the only cause of it.
func blameStoppedRun(ctx context.Context, result *CaseResult) {
	if result.Status != CaseFailed {
		return
	}
	stopped := context.Cause(ctx)
	if stopped == nil {
		return
	}
	var detail textbuf.Buffer
	result.Verdict.Detail = detail.Str("the run was stopped while this case ran (").Err(stopped).
		Str("): ").Str(result.Verdict.Detail).String()
}
