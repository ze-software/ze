// Design: docs/architecture/api/commands.md -- unified RFC 9003 Shutdown Communication contract
// RFC: standards/rfc/short/rfc9003.md -- Section 2 and Section 3 length and UTF-8 rules
// Related: admin.go -- buildValidatedShutdownData and shutdownCommunicationRefusal
// Related: peer.go -- handleTeardown
// Related: notify.go -- handlePeerNotify

package peer

import (
	"errors"
	"net/netip"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestTeardownAndNotifyShareShutdownContract verifies that request peer
// teardown and request peer notify enforce the exact same RFC 9003 Shutdown
// Communication length (0..128 octets) and UTF-8 validation contract.
//
// VALIDATES: spec-bgp-one-off-defects-2-bgp-plugins AC-1 -- 0-octet, 128-octet
// (ASCII and multi-byte UTF-8) messages succeed on both commands, while
// 129-octet and invalid UTF-8 messages return the exact same opererr refusal
// without closing the peer session, both directly and through Dispatcher.
// PREVENTS: teardown silently truncating over-length or invalid UTF-8 messages
// via BuildShutdownData while notify refuses them.
func TestTeardownAndNotifyShareShutdownContract(t *testing.T) {
	const peerIP = "192.0.2.1"
	subcodes := []uint8{message.NotifyCeaseAdminShutdown, message.NotifyCeaseAdminReset}

	t.Run("zero-octet empty message succeeds on both", func(t *testing.T) {
		for _, subcode := range subcodes {
			subStr := strconv.Itoa(int(subcode))

			tdReactor := &mockReactor{}
			tdCtx := newTestContext(tdReactor)
			tdCtx.Peer = peerIP
			tdResp, tdErr := handleTeardown(tdCtx, commandtest.Args(subStr))
			require.NoError(t, tdErr)
			assert.Equal(t, plugin.StatusDone, tdResp.Status)
			require.Len(t, tdReactor.teardownCalls, 1)
			assert.Equal(t, uint8(message.NotifyCease), tdReactor.teardownCalls[0].code)
			assert.Equal(t, subcode, tdReactor.teardownCalls[0].subcode)

			ntReactor := &mockReactor{}
			ntCtx := newTestContext(ntReactor)
			ntCtx.Peer = peerIP
			ntResp, ntErr := handlePeerNotify(ntCtx, notifyArgs(t, "6", subStr))
			require.NoError(t, ntErr)
			assert.Equal(t, plugin.StatusDone, ntResp.Status)
			require.Len(t, ntReactor.teardownCalls, 1)
			assert.Equal(t, uint8(message.NotifyCease), ntReactor.teardownCalls[0].code)
			assert.Equal(t, subcode, ntReactor.teardownCalls[0].subcode)
			assert.Empty(t, ntReactor.teardownCalls[0].data)
		}
	})

	t.Run("128-octet valid UTF-8 boundary succeeds identically on both", func(t *testing.T) {
		validMessages := []struct {
			name string
			msg  string
		}{
			{"ascii-128", strings.Repeat("a", message.MaxShutdownMessageLen)},
			{"utf8-multibyte-128", strings.Repeat("é", message.MaxShutdownMessageLen/2)},
		}
		for _, vm := range validMessages {
			require.Len(t, vm.msg, message.MaxShutdownMessageLen)
			for _, subcode := range subcodes {
				subStr := strconv.Itoa(int(subcode))
				wantWire := append([]byte{byte(message.MaxShutdownMessageLen)}, []byte(vm.msg)...)

				tdReactor := &mockReactor{}
				tdCtx := newTestContext(tdReactor)
				tdCtx.Peer = peerIP
				tdResp, tdErr := handleTeardown(tdCtx, commandtest.Args(subStr, vm.msg))
				require.NoError(t, tdErr, "%s subcode %d", vm.name, subcode)
				assert.Equal(t, plugin.StatusDone, tdResp.Status)
				require.Len(t, tdReactor.teardownCalls, 1)
				assert.Equal(t, wantWire, tdReactor.teardownCalls[0].data)
				tdData, ok := tdResp.Data.(plugin.Map)
				require.True(t, ok)
				assert.Equal(t, vm.msg, tdData["shutdown-message"])

				ntReactor := &mockReactor{}
				ntCtx := newTestContext(ntReactor)
				ntCtx.Peer = peerIP
				ntResp, ntErr := handlePeerNotify(ntCtx, notifyArgs(t, "6", subStr, vm.msg))
				require.NoError(t, ntErr, "%s subcode %d", vm.name, subcode)
				assert.Equal(t, plugin.StatusDone, ntResp.Status)
				require.Len(t, ntReactor.teardownCalls, 1)
				assert.Equal(t, wantWire, ntReactor.teardownCalls[0].data)
			}
		}
	})

	t.Run("129-octet and invalid UTF-8 return identical opererr refusal on both", func(t *testing.T) {
		invalidMessages := []struct {
			name string
			msg  string
		}{
			{"ascii-129", strings.Repeat("a", message.MaxShutdownMessageLen+1)},
			{"utf8-multibyte-130", strings.Repeat("é", message.MaxShutdownMessageLen/2+1)},
			{"invalid-utf8-octet", "maintenance\xffwindow"},
			{"overlong-utf8-shortest-form", "bad\xc0\xafseq"},
		}
		for _, im := range invalidMessages {
			for _, subcode := range subcodes {
				subStr := strconv.Itoa(int(subcode))

				tdReactor := &mockReactor{}
				tdCtx := newTestContext(tdReactor)
				tdCtx.Peer = peerIP
				tdResp, tdErr := handleTeardown(tdCtx, commandtest.Args(subStr, im.msg))

				ntReactor := &mockReactor{}
				ntCtx := newTestContext(ntReactor)
				ntCtx.Peer = peerIP
				ntResp, ntErr := handlePeerNotify(ntCtx, notifyArgs(t, "6", subStr, im.msg))

				require.Error(t, tdErr, "%s subcode %d teardown", im.name, subcode)
				require.Error(t, ntErr, "%s subcode %d notify", im.name, subcode)
				assert.ErrorIs(t, tdErr, message.ErrTeardownTextRefused)
				assert.ErrorIs(t, ntErr, message.ErrTeardownTextRefused)

				tdOpErr, tdIsOp := errors.AsType[*opererr.Error](tdErr)
				ntOpErr, ntIsOp := errors.AsType[*opererr.Error](ntErr)
				require.True(t, tdIsOp, "teardown must return *opererr.Error")
				require.True(t, ntIsOp, "notify must return *opererr.Error")
				assert.NotEmpty(t, tdOpErr.Fix())
				assert.Equal(t, ntOpErr.Error(), tdOpErr.Error(), "teardown and notify must return identical error text")

				assert.Equal(t, plugin.StatusError, tdResp.Status)
				assert.Equal(t, plugin.StatusError, ntResp.Status)
				assert.Equal(t, ntResp.Error, tdResp.Error, "teardown and notify must return identical response error")

				assert.Empty(t, tdReactor.teardownCalls, "refused teardown must not close session")
				assert.Empty(t, ntReactor.teardownCalls, "refused notify must not close session")
			}
		}
	})

	t.Run("dispatch wiring refuses 129-octet identically on both commands", func(t *testing.T) {
		longMsg := strings.Repeat("x", message.MaxShutdownMessageLen+1)
		peerInfo := []plugin.PeerInfo{
			{Address: netip.MustParseAddr(peerIP), PeerAS: rpc.RemoteASOf(65001), State: plugin.PeerStateEstablished},
		}

		tdReactor := &mockReactor{peers: peerInfo}
		tdCtx := newDispatchContext(tdReactor)
		tdResp, tdErr := tdCtx.Server.Dispatcher().Dispatch(tdCtx, "request peer "+peerIP+" teardown 2 "+longMsg)

		ntReactor := &mockReactor{peers: peerInfo}
		ntCtx := newDispatchContext(ntReactor)
		ntResp, ntErr := ntCtx.Server.Dispatcher().Dispatch(ntCtx, "request peer "+peerIP+" notify 6 2 "+longMsg)

		require.Error(t, tdErr)
		require.Error(t, ntErr)
		assert.ErrorIs(t, tdErr, message.ErrTeardownTextRefused)
		assert.ErrorIs(t, ntErr, message.ErrTeardownTextRefused)
		assert.Equal(t, plugin.StatusError, tdResp.Status)
		assert.Equal(t, plugin.StatusError, ntResp.Status)
		assert.Equal(t, ntResp.Error, tdResp.Error)
		assert.Empty(t, tdReactor.teardownCalls)
		assert.Empty(t, ntReactor.teardownCalls)
	})
}
