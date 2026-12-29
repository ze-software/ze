// Design: docs/architecture/aaa-tacacs.md -- RADIUS accounting failover and server monitoring
// Related: client.go -- askChosen, Client.EnableAccountingMonitor
// Related: silent_server.go -- route, noteResult, checkServer

package radius

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/test/sim"
)

func accountingResponseOnly(req []byte) [][]byte {
	return [][]byte{buildResponse(CodeAccountingResp, req, downTestSecret)}
}

func accountingOrder(client *Client) []string {
	order, _ := client.route(&Packet{Code: CodeAccountingReq}, aaa.AnyServer, "")
	out := make([]string, len(order))
	for i, srv := range order {
		out[i] = srv.Address
	}
	return out
}

// VALIDATES: askChosen budgets remaining parent-context time across multiple
// accounting servers so a silent earlier server cannot starve failover before
// the caller's bound expires.
func TestAccountingDeadlineBudgetFailsOverAcrossServers(t *testing.T) {
	t.Run("two servers", func(t *testing.T) {
		first := newScriptedServer(t, noAnswer)
		second := newScriptedServer(t, accountingResponseOnly)
		// Single server schedule is 150 + 300 + 600 = 1050ms; 400ms parent bound
		// must still split across both servers so second answers.
		client, err := NewClient(ClientConfig{
			Servers: []Server{
				{Address: first.addr, SharedKey: downTestSecret},
				{Address: second.addr, SharedKey: downTestSecret},
			},
			Timeout: 150 * time.Millisecond,
			Retries: 3,
		})
		require.NoError(t, err)
		t.Cleanup(func() { _ = client.Close() })

		ctx, cancel := context.WithTimeout(t.Context(), 400*time.Millisecond)
		defer cancel()
		resp, err := client.SendToServers(ctx, &Packet{
			Code:  CodeAccountingReq,
			Attrs: []Attr{{Type: AttrAcctStatusType, Value: AttrUint32(AcctStatusStart)}},
		})
		require.NoError(t, err)
		require.Equal(t, uint8(CodeAccountingResp), resp.Code)
		assert.NotEmpty(t, first.received())
		assert.Len(t, second.received(), 1)
	})

	t.Run("three servers first two silent", func(t *testing.T) {
		first := newScriptedServer(t, noAnswer)
		second := newScriptedServer(t, noAnswer)
		third := newScriptedServer(t, accountingResponseOnly)
		client, err := NewClient(ClientConfig{
			Servers: []Server{
				{Address: first.addr, SharedKey: downTestSecret},
				{Address: second.addr, SharedKey: downTestSecret},
				{Address: third.addr, SharedKey: downTestSecret},
			},
			Timeout: 150 * time.Millisecond,
			Retries: 3,
		})
		require.NoError(t, err)
		t.Cleanup(func() { _ = client.Close() })

		ctx, cancel := context.WithTimeout(t.Context(), 600*time.Millisecond)
		defer cancel()
		resp, err := client.SendToServers(ctx, &Packet{
			Code:  CodeAccountingReq,
			Attrs: []Attr{{Type: AttrAcctStatusType, Value: AttrUint32(AcctStatusStart)}},
		})
		require.NoError(t, err)
		require.Equal(t, uint8(CodeAccountingResp), resp.Code)
		assert.NotEmpty(t, first.received())
		assert.NotEmpty(t, second.received())
		assert.Len(t, third.received(), 1)
	})
}

// VALIDATES: a dedicated accounting monitor marks a silent accounting server
// down, tries healthy accounting servers first while still falling back to
// down servers last, sends no Access-Request probes to accounting ports,
// allows retry after ServerCheckInterval cooldown, and Close returns promptly.
func TestAccountingMonitorTracksSilentServerAndRecoversAfterCooldown(t *testing.T) {
	t.Run("down server asked last without Access-Request probes", func(t *testing.T) {
		var firstAnswer, secondAnswer atomic.Bool
		secondAnswer.Store(true)
		var sawAccessProbe atomic.Bool

		first := newScriptedServer(t, func(req []byte) [][]byte {
			pkt, err := Decode(req)
			if err == nil && pkt.Code == CodeAccessRequest {
				sawAccessProbe.Store(true)
			}
			if firstAnswer.Load() {
				return accountingResponseOnly(req)
			}
			return nil
		})
		second := newScriptedServer(t, func(req []byte) [][]byte {
			if secondAnswer.Load() {
				return accountingResponseOnly(req)
			}
			return nil
		})

		clock := sim.NewFakeClock(time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC))
		client, err := NewClient(ClientConfig{
			Servers: []Server{
				{Address: first.addr, SharedKey: downTestSecret},
				{Address: second.addr, SharedKey: downTestSecret},
			},
			Timeout:           80 * time.Millisecond,
			Retries:           1,
			Clock:             clock,
			MonitorAccounting: true,
		})
		require.NoError(t, err)
		t.Cleanup(func() { _ = client.Close() })

		sendRecord := func(status uint32) {
			t.Helper()
			resp, err := client.SendToServers(t.Context(), &Packet{
				Code:  CodeAccountingReq,
				Attrs: []Attr{{Type: AttrAcctStatusType, Value: AttrUint32(status)}},
			})
			require.NoError(t, err)
			require.Equal(t, uint8(CodeAccountingResp), resp.Code)
		}

		// Record 1: silent primary is marked down and fails over to secondary.
		sendRecord(AcctStatusStart)
		require.Len(t, first.received(), 1)
		require.Len(t, second.received(), 1)

		// Record 2: goes directly to healthy secondary without touching down primary.
		sendRecord(AcctStatusInterimUpdate)
		assert.Len(t, first.received(), 1, "down primary must be ordered last")
		assert.Len(t, second.received(), 2)
		assert.False(t, sawAccessProbe.Load(), "accounting monitor must not send Access-Request probes")

		// Record 3: secondary goes silent while primary recovers; down primary is still tried last.
		secondAnswer.Store(false)
		firstAnswer.Store(true)
		sendRecord(AcctStatusStop)
		assert.Len(t, second.received(), 3)
		assert.Len(t, first.received(), 2, "down accounting server must still be tried last")
		assert.Equal(t, []string{first.addr, second.addr}, accountingOrder(client), "valid accounting response marks primary up")
	})

	t.Run("cooldown recovery and prompt Close", func(t *testing.T) {
		first := newScriptedServer(t, noAnswer)
		second := newScriptedServer(t, accountingResponseOnly)
		clock := sim.NewFakeClock(time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC))
		client, err := NewClient(ClientConfig{
			Servers: []Server{
				{Address: first.addr, SharedKey: downTestSecret},
				{Address: second.addr, SharedKey: downTestSecret},
			},
			Timeout:           50 * time.Millisecond,
			Retries:           1,
			Clock:             clock,
			MonitorAccounting: true,
		})
		require.NoError(t, err)

		resp, err := client.SendToServers(t.Context(), &Packet{
			Code:  CodeAccountingReq,
			Attrs: []Attr{{Type: AttrAcctStatusType, Value: AttrUint32(AcctStatusStart)}},
		})
		require.NoError(t, err)
		require.Equal(t, uint8(CodeAccountingResp), resp.Code)
		require.Equal(t, []string{second.addr, first.addr}, accountingOrder(client))

		// Advance past cooldown: monitor returns server to eligible without any Access-Request.
		require.True(t, clock.AwaitTimers(1, downTestWait), "cooldown timer is armed")
		clock.Add(aaa.ServerCheckInterval + time.Millisecond)
		require.Eventually(t, func() bool {
			return len(accountingOrder(client)) == 2 && accountingOrder(client)[0] == first.addr
		}, downTestWait, 5*time.Millisecond)
		assert.Len(t, first.received(), 1)

		// Now mark it down again and ensure Close exits immediately without waiting for cooldown.
		resp, err = client.SendToServers(t.Context(), &Packet{
			Code:  CodeAccountingReq,
			Attrs: []Attr{{Type: AttrAcctStatusType, Value: AttrUint32(AcctStatusInterimUpdate)}},
		})
		require.NoError(t, err)
		require.Equal(t, uint8(CodeAccountingResp), resp.Code)
		require.Equal(t, []string{second.addr, first.addr}, accountingOrder(client))

		require.True(t, clock.AwaitTimers(1, downTestWait), "second cooldown timer is armed")
		closed := make(chan error, 1)
		go func() { closed <- client.Close() }()
		select {
		case err := <-closed:
			require.NoError(t, err)
		case <-time.After(2 * time.Second):
			require.FailNow(t, "Close waited for accounting cooldown timer")
		}
	})
}
