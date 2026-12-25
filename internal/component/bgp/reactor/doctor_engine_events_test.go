// Design: docs/architecture/doctor-and-health-checks.md -- BGP events visible to recent-events.
package reactor

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/internal/core/report"
)

// A double return leaves the free list intact and gives the operator one incident.
func TestBGPBufferDefectRaisesOnce(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	block := &bufBlock{total: 1, inUse: []bool{true}}
	block.put(0)
	require.Empty(t, report.Errors(0))
	block.put(0)
	block.put(0)
	require.Equal(t, []int{0}, block.free)
	issues := sessionProblemEvents(diagnostic.CodeDoctorInternalDefect)
	require.Len(t, issues, 1)
	require.Contains(t, issues[0].Message, "twice")
	require.Equal(t, "ze show errors", issues[0].Fix)
}

// Refusing a malformed batch tells the named sender and preserves the reason in doctor.
func TestBGPPluginRequestRefusalRaisesOnce(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	adapter, _, cache := fastpathSetup(t, 1, 1234)
	t.Cleanup(cache.Stop)
	for range 2 {
		err := adapter.ForwardUpdatesDirect([]uint64{1234}, nil, "route-sender", plugin.SenderOf(keytest.Default("route-sender")))
		require.ErrorIs(t, err, errNoDestinations)
	}
	issues := sessionProblemEvents(diagnostic.CodeDoctorPluginRequestRefused)
	require.Len(t, issues, 1)
	require.Equal(t, "route-sender", issues[0].Subject)
	require.Contains(t, issues[0].Message, "destination")
	require.Equal(t, "ze show system subsystem list", issues[0].Fix)
}

// An operator can send opaque bytes through the raw diagnostic command. Their
// framing belongs to the caller. Buffered ordinary output keeps Ze's framing.
func TestOutboundFramingIdentifiesWriter(t *testing.T) {
	for _, tc := range []struct {
		name   string
		broken bool
		split  int
	}{
		{"ordinary-valid", false, 0},
		{"ordinary-invalid", true, 0},
		{"ordinary-valid-split-header", false, 12},
		{"ordinary-invalid-split-header", true, 12},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)
			peer, conn := rawOwnershipPeer(t)
			session := peer.session
			session.wireWriter = &observedBGPWriter{writer: conn, session: session}
			session.bufWriter = bufio.NewWriterSize(session.wireWriter, 4096)
			ordinary := rawOwnershipPacket(nil, msgtype.TypeKEEPALIVE)
			raw := bytes.Clone(ordinary)
			binary.BigEndian.PutUint16(raw[16:18], message.HeaderLen-1)
			if tc.broken {
				ordinary = bytes.Clone(raw)
			}
			if tc.split != 0 {
				_, err := session.wireWriter.Write(ordinary[:tc.split])
				require.NoError(t, err)
			}
			_, err := session.bufWriter.Write(ordinary[tc.split:])
			require.NoError(t, err)
			session.writePending = true
			require.NoError(t, session.SendRawMessage(0, raw))
			require.Equal(t, append(ordinary, raw...), conn.closeBytes)
			require.True(t, conn.closed)
			issues := sessionProblemEvents(diagnostic.CodeDoctorInternalDefect)
			if tc.broken {
				require.Len(t, issues, 1)
				require.Contains(t, issues[0].Message, "frame length")
				require.Equal(t, "ze show errors", issues[0].Fix)
			} else {
				require.Empty(t, issues, "caller-owned diagnostic bytes were blamed on the BGP encoder")
			}
		})
	}
}
