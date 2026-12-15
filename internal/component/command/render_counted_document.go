// Design: docs/architecture/api/ipc_protocol.md -- counted document rendering.
// Related: pipe.go -- the canonical document pipe plan and operators.
package command

import (
	"errors"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// RenderCountedDocumentWithOptions renders a completed document through a
// remote pipe chain with explicit terminal width, depth and orientation.
// Presentation preserves its original counts. A selection or count
// operator reports the count its actual output earned before final presentation.
// Original refused records remain refused. The caller MUST retain the
// producer's failure and warning beside this result. No transport I/O happens
// here, so a pipe refusal remains distinct from a later failed write.
func RenderCountedDocumentWithOptions(
	input, sessionFormat, document string,
	count, faults uint64,
	opts RenderOptions,
) (string, RecordAnswer, error) {
	plan, problem := prepareDocumentPipesWithOptions(input, sessionFormat, false, opts)
	if problem != "" {
		return "", RecordAnswer{}, errors.New(problem)
	}
	last := countedDocumentLastSelection(plan.ops)
	var rendered string
	if last < 0 {
		rendered, problem = applyPipesStyled(document, plan.ops, plan.meta, plan.style)
	} else {
		// Each selection runs once on the original document. Count its actual
		// result before a later format adds table lines or wrapper metadata.
		// Both segments retain the whole chain's field ordering and render options.
		// The style keeps the whole chain, so a `| match` in the first segment
		// still knows the chain renders `| text` or `| table` and searches the
		// rendered row, and the cells the second segment draws are judged over
		// every operation before its format (tableStyle.cellsAt).
		style := plan.style
		style.request = columnsInChain(plan.ops)
		style = applyRenderModifiers(style, plan.ops).withChain(plan.ops)
		rendered, problem = applyPipesWithStyle(document, plan.ops[:last+1], nil, style, pipeSurfaceOneShot)
		if problem != "" {
			return "", RecordAnswer{}, errors.New(problem)
		}
		count = renderedRecordCount(rendered, false)
		meta := plan.meta
		if !chainInjectsMetadata(plan.ops, meta) {
			meta = nil
		}
		style.chainAt = last + 1
		rendered, problem = applyPipesWithStyle(rendered, plan.ops[last+1:], meta, style, pipeSurfaceOneShot)
	}
	if problem != "" {
		return "", RecordAnswer{}, errors.New(problem)
	}
	if count > ^uint64(0)-faults {
		return "", RecordAnswer{}, opererr.New("Cannot render the command answer",
			"Its selected records and retained refused records exceed the answer counter limit", "ze show errors")
	}
	return rendered, RecordAnswer{Type: rpc.AnswerTypeDocument, Count: count, Faults: faults}, nil
}

// Only these operators change the number of records an answer holds. Aliases
// and command-owned filters have already been resolved by the pipe parser.
func countedDocumentLastSelection(ops []pipeOp) int {
	last := -1
	for index, op := range ops {
		// This predicate selects cardinality-changing operators, not formats.
		//exhaustive:ignore
		switch op.kind {
		case pipeMatch, pipeExclude, pipeWhere, pipeCount, pipeFirst, pipeLast, pipeGet, pipeStatus, pipeSummary:
			last = index
		}
	}
	return last
}

// documentPipePlan is the canonical preparation shared by document formatters.
// Its operators and metadata are read-only after preparation.
type documentPipePlan struct {
	command string
	ops     []pipeOp
	meta    pipeChainMeta
	style   tableStyle
	// declared is the operations the command declares, in chain order, for
	// its handler (partitionPipeChain). ops holds the residual chain.
	declared []PipeOperation
}

func prepareDocumentPipes(input, sessionFormat string, saveAllowed bool) (documentPipePlan, string) {
	return prepareDocumentPipesWithOptions(input, sessionFormat, saveAllowed, RenderOptions{})
}

func prepareDocumentPipesWithOptions(input, sessionFormat string, saveAllowed bool, opts RenderOptions) (documentPipePlan, string) {
	// The surface reads the line the dispatcher runs (CanonicalLine), so a view
	// word or default-selector value typed after the command shapes the answer
	// here as its pipe stage does, and a refused word is answered before the
	// chain is checked against the command's operations. A daemon surface
	// reads it with its dispatcher's resolver (RenderOptions.Resolve), so the
	// formatter judges the line under the command the dispatcher runs.
	resolve := opts.Resolve
	// refuse-by-default: guards prepareDocumentPipesWithOptions -- a caller in a process with no dispatcher (the client, the offline editor, a local route) passes none, and this process's own resolver is the one that knows its commands.
	if resolve == nil {
		resolve = dispatchedCommand
	}
	canonical, err := canonicalLineWith(input, resolve)
	if err != nil {
		return documentPipePlan{}, err.Error()
	}
	return prepareCanonicalDocumentPipes(canonical, sessionFormat, saveAllowed, opts)
}

// prepareCanonicalDocumentPipes is prepareDocumentPipesWithOptions over a line
// CanonicalLine already answered, for a route that judged the line itself and
// reads its arguments from the same canonical line (ServeLocalWithOptions,
// ServeOfflineDataWithOptions), so the line is judged once.
func prepareCanonicalDocumentPipes(input, sessionFormat string, saveAllowed bool, opts RenderOptions) (documentPipePlan, string) {
	var plan documentPipePlan
	var err error
	plan.command, plan.ops, err = parseExecutionPipeChain(input)
	if err != nil {
		return plan, err.Error()
	}
	plan.style = tableStyleForCommand(plan.command)
	part := partitionPipeChain(plan.command, plan.ops)
	plan.style = applyRenderOptions(plan.style, opts, part.renderDepth).forView(part.view)
	plan.command, plan.declared, plan.ops, plan.meta = part.command, part.declared, part.residual, part.meta
	if problem := validatePipesForSurfaceAfterReplace(plan.command, plan.ops, pipeSurfaceOneShot, saveAllowed, part.answerReplaced); problem != "" {
		return plan, problem
	}
	if !hasFormatOp(plan.ops) {
		plan.ops = append(plan.ops, pipeOp{kind: defaultFormatFor(plan.command, sessionFormat)})
	}
	return plan, ""
}
