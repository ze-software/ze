package ipc

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestSendConfigVerifyWithOriginAndWarnings verifies that
// SendConfigVerifyWithOrigin and SendConfigOperationVerify carry Origin on the
// wire and decode Warnings in the response.
//
// VALIDATES: AC-1 and AC-2 on ipc.PluginConn.
// PREVENTS: IPC wrapper dropping Origin or Warnings.
func TestSendConfigVerifyWithOriginAndWarnings(t *testing.T) {
	t.Parallel()

	origin := &rpc.VerifyOrigin{
		Surface:    "ssh",
		RemoteAddr: "198.51.100.7",
		SessionRoute: &rpc.SessionRoute{
			EgressInterface: "eth0",
			RoutePrefix:     "198.51.100.0/24",
			RouteProtocol:   "static",
			NextHop:         "192.0.2.254",
		},
	}
	wantWarnings := []rpc.VerifyWarning{
		{Code: "static-risk", Severity: rpc.VerifyWarningSeverityRisk, Subject: "198.51.100.0/24", Message: "drops SSH path", Fix: "commit confirmed 120"},
	}

	t.Run("config-verify", func(t *testing.T) {
		t.Parallel()
		engineConn, pluginConn := newTestPluginConn(t)
		done := make(chan struct {
			out *rpc.ConfigVerifyOutput
			err error
		}, 1)
		go func() {
			out, err := engineConn.SendConfigVerifyWithOrigin(context.Background(), []rpc.ConfigSection{{Root: "static", Data: `{}`}}, origin)
			done <- struct {
				out *rpc.ConfigVerifyOutput
				err error
			}{out, err}
		}()

		req, err := pluginConn.ReadRequest(context.Background())
		require.NoError(t, err)
		assert.Equal(t, "ze-plugin-callback:config-verify", req.Method)
		var input rpc.ConfigVerifyInput
		require.NoError(t, json.Unmarshal(req.Params, &input))
		assert.Equal(t, origin, input.Origin)

		require.NoError(t, pluginConn.SendResult(context.Background(), req.ID, &rpc.ConfigVerifyOutput{
			Status:   rpc.StatusOK,
			Warnings: wantWarnings,
		}))

		r := <-done
		require.NoError(t, r.err)
		assert.Equal(t, wantWarnings, r.out.Warnings)
	})

	t.Run("config-operation-verify", func(t *testing.T) {
		t.Parallel()
		engineConn, pluginConn := newTestPluginConn(t)
		done := make(chan struct {
			out *rpc.ConfigOperationVerifyOutput
			err error
		}, 1)
		go func() {
			out, err := engineConn.SendConfigOperationVerify(context.Background(), &rpc.ConfigOperationVerifyInput{
				TransactionID: "tx-1",
				Operation:     rpc.ConfigOperation{ID: "op-1", Root: "static", Owner: "static", Verb: rpc.VerbModify},
				Origin:        origin,
			})
			done <- struct {
				out *rpc.ConfigOperationVerifyOutput
				err error
			}{out, err}
		}()

		req, err := pluginConn.ReadRequest(context.Background())
		require.NoError(t, err)
		assert.Equal(t, "ze-plugin-callback:config-operation-verify", req.Method)
		var input rpc.ConfigOperationVerifyInput
		require.NoError(t, json.Unmarshal(req.Params, &input))
		assert.Equal(t, origin, input.Origin)

		require.NoError(t, pluginConn.SendResult(context.Background(), req.ID, &rpc.ConfigOperationVerifyOutput{
			Status:   rpc.StatusOK,
			Warnings: wantWarnings,
		}))

		r := <-done
		require.NoError(t, r.err)
		assert.Equal(t, wantWarnings, r.out.Warnings)
	})
}
