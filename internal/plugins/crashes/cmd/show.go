// Design: docs/architecture/diagnostics/crash-capture.md -- show crashes RPC handler

package cmd

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/plugins/crashes"
)

func handleShowCrashes(validated command.ValidatedArgs) (*plugin.Response, error) {
	selection, refusal := crashes.CrashSelection(validated)
	if refusal != "" {
		return plugin.OperatorErrorResponse(opererr.New("show crashes: "+refusal, "the listing names each stored report by its file name", crashes.SelectExample)), nil
	}
	// A name no stored report carries is refused, listing the stored reports,
	// on this route and the offline fallback alike (RefuseUnknownReport).
	if unknown := crashes.RefuseUnknownReport(selection); unknown != nil {
		return plugin.OperatorErrorResponse(unknown), nil
	}
	// `| latest` with no report stored answers the message ShowAnswer
	// carries, as a completed answer: found decides only the exit code of the
	// offline fallback, which has no answer status to carry it.
	answer, _ := crashes.ShowAnswer(selection)
	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map(answer)}, nil
}
