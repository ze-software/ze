// Design: docs/architecture/api/commands.md -- per-command declarations: the finisher a command's owner registers for its providers' answers
// Related: provider_forward.go -- forwardToProvider, which hands both of its routes' answers here

package dispatch

import (
	"encoding/json"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// finishProviderAnswer completes, in place, the answer a protocol provider of
// the command name gave, with the finisher that command's owner registered
// (command.RegisterProviderAnswerFinisher). A command that registered none, a
// failed answer and one with no data pass as they came.
//
// resp keeps its identity, because a streamed plugin answer completes the very
// response it was handed in when its walk ends (streamedPluginResponse).
func finishProviderAnswer(name string, resp *plugin.Response, err error) {
	if err != nil {
		return
	}
	if resp == nil {
		return
	}
	if resp.Data == nil {
		return
	}
	if resp.Status == plugin.StatusError {
		return
	}
	finisher, registered := command.ProviderAnswerFinisherFor(name)
	if !registered {
		return
	}
	if records, generated := plugin.RecordRows(resp); generated {
		if rows, finishes := finisher.FinishRows(records.Key, records.Fields); finishes {
			resp.Data = finishedRecords(resp, records, rows)
		}
		return
	}
	document, marshalErr := json.Marshal(resp.Data)
	if marshalErr != nil {
		// The payload renders nowhere, and the surface that flattens the
		// answer reports this same failure to the caller.
		return
	}
	if finished, changed := finisher.FinishDocument(document); changed {
		resp.Data = plugin.RawJSON(finished)
	}
}

// finishedRecords is records with each row it produces handed to finisher as
// the row passes, and the finisher's scalars beside the rows once the walk has
// ended. It holds one row at a time, in one reused buffer. A rejected row is
// not a row of the answer, so the finisher does not see it.
//
// A walk that did not run to its end states no scalar, its own included: a
// counter of the rows that did arrive would read as the whole answer's. resp is
// the response the walk completes, read once the walk has ended.
func finishedRecords(resp *plugin.Response, records plugin.Records, finisher command.ProviderRowsFinisher) plugin.Records {
	walk, stated, stopped := records.Rows, records.Scalars, records.Stopped
	ended := false
	records.Rows = func(yield func(rpc.RowRecord) bool) {
		if walk != nil {
			var row rpc.RawRow
			for record := range walk {
				if record.Fault == nil && record.Item != nil {
					row = record.Item.AppendTo(row[:0])
					finisher.Row(row)
					record.Item = &row
				}
				if !yield(record) {
					return
				}
			}
		}
		ended = true
	}
	records.Scalars = func() []rpc.EnvelopeScalar {
		// The reader stopped the walk.
		if !ended {
			return nil
		}
		// The plugin's answer broke off, or ended on a failure.
		if stopped != nil && stopped() {
			return nil
		}
		// The producer failed after its last row and said so on its response.
		if resp.Error != "" {
			return nil
		}
		if resp.Status == plugin.StatusError {
			return nil
		}
		if stated == nil {
			return finisher.Scalars(nil)
		}
		return finisher.Scalars(stated())
	}
	return records
}
