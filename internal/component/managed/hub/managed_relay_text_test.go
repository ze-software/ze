// VALIDATES: the error and warning text of a finite relay answer reaches the caller
// without control characters, and a refusal stays one when nothing readable is left.
// PREVENTS: a device that sends escape sequences to the terminal of the operator.

package hub

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/pkg/fleet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func TestRelayErrorTextIsSafeForATerminal(t *testing.T) {
	const sent = "refused\x1b[2J\u009b1m here"
	const shown = "refused[2J1m here"
	row := rpc.Record{Item: json.RawMessage(`{"n":1}`)}
	srv, _ := startTestManagedServer(t)
	request := relayBoundsRequest("show rows")

	// answerWith runs an answer of records that ends with tail through the hub.
	answerWith := func(t *testing.T, answerType string, tail rpc.AnswerTail, records ...rpc.Record) *plugin.Response {
		t.Helper()
		answer := rpc.NewAnswer(rpc.AnswerTail{Type: answerType}, tail, func(yield func(rpc.Record) bool) {
			for _, record := range records {
				if !yield(record) {
					return
				}
			}
		})
		kept, cut := drainRelayRecords(answer, fleet.RelayOutputBytesMax)
		require.False(t, cut)
		if answerType == rpc.AnswerTypeDocument {
			return srv.buildDocumentResponse(request, 7, answer, kept)
		}
		resp := srv.buildStreamedResponse(request, 7, answer, kept)
		_, err := json.Marshal(resp.Data) // the walk completes the response
		require.NoError(t, err)
		return resp
	}

	t.Run("refused request", func(t *testing.T) {
		resp := srv.handleCallAnswerError(request, 7, &rpc.RPCCallError{Message: sent}, relayEndNone, false, time.Second)
		require.Equal(t, shown, resp.Error)
	})
	t.Run("document with no data", func(t *testing.T) {
		require.Equal(t, shown, answerWith(t, rpc.AnswerTypeDocument, rpc.AnswerTail{Message: sent}).Error)
	})
	t.Run("document with data", func(t *testing.T) {
		require.Equal(t, shown, answerWith(t, rpc.AnswerTypeDocument, rpc.AnswerTail{Count: 1, Message: sent}, row).Error)
	})
	t.Run("rows", func(t *testing.T) {
		require.Equal(t, shown, answerWith(t, rpc.AnswerTypeMap, rpc.AnswerTail{Count: 1, Message: sent}, row).Error)
	})
	t.Run("warning", func(t *testing.T) {
		tail := rpc.AnswerTail{Count: 1, Warning: true, Warnings: []string{sent}}
		require.Equal(t, []string{shown}, answerWith(t, rpc.AnswerTypeDocument, tail, row).Warnings)
	})
	t.Run("nothing readable", func(t *testing.T) {
		resp := answerWith(t, rpc.AnswerTypeDocument, rpc.AnswerTail{Message: "\x1b\x07"})
		require.Equal(t, plugin.StatusError, resp.Status)
		require.Equal(t, relayTextUnreadable, resp.Error)
	})
}
