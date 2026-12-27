// Design: docs/architecture/exabgp-bridge.md -- lazy router-ID lookup and cache invalidation in bridgerun.
// Related: script.go -- script.batch, ensurePeerRouterIDs, invalidateRouterIDs.

package bridgerun

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/exabgp/bridge"
)

const (
	testSessionFactsCmd  = "show bgp peer | session-facts"
	testNHPeerV4         = "192.0.2.1"
	testNHPeerV6A        = "2001:db8::1"
	testNHPeerV6B        = "2001:db8::2"
	testNHRIDA           = "192.0.2.99"
	testNHRIDB           = "192.0.2.100"
	testNHDone           = "done\n"
	testNHSendBGP        = "send bgp "
	testNHUpdateTextNHop = " update text nhop "
	testNHReqPeer        = "request peer "
	testNHFlushSuffix    = " flush"
)

type sessionFactsDispatcher struct {
	mu         sync.Mutex
	commands   []string
	factsReply json.RawMessage
	factsErr   error
	factsCalls int
}

func (d *sessionFactsDispatcher) DispatchCommand(_ context.Context, command string) (string, json.RawMessage, error) {
	d.mu.Lock()
	d.commands = append(d.commands, command)
	isFacts := command == testSessionFactsCmd
	if isFacts {
		d.factsCalls++
	}
	reply := d.factsReply
	err := d.factsErr
	d.mu.Unlock()

	if isFacts {
		if err != nil {
			return "", nil, err
		}
		return "ok", reply, nil
	}
	return "ok", nil, nil
}

func (d *sessionFactsDispatcher) setFacts(reply json.RawMessage) {
	d.mu.Lock()
	d.factsReply = reply
	d.mu.Unlock()
}

func (d *sessionFactsDispatcher) takeCommands() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := append([]string(nil), d.commands...)
	d.commands = nil
	return out
}

func (d *sessionFactsDispatcher) sessionFactsCalls() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.factsCalls
}

func drainControlAnswers(s *script) string {
	var sb strings.Builder
	for {
		select {
		case line := <-s.control:
			sb.Write(line)
		default:
			return sb.String()
		}
	}
}

func newTestScript() *script {
	var apiSetting atomic.Uint32
	apiSetting.Store(uint32(bridge.APIVersionAuto))
	return newScript(
		slogutil.DiscardLogger(),
		bridge.Translator{Families: []string{"ipv4/unicast"}, OwnEndpointName: "svc"},
		&apiSetting,
		Script{Name: "svc", Encoder: bridge.EncoderText},
	)
}

// TestBridgerunAnnounceSelfIPv6QueriesRouterID proves AC-12 live resolution in
// bridgerun: lazy `show bgp peer | session-facts` lookup on `next-hop self`,
// cache reuse across batches, invalidation on `create neighbor` and
// `delete neighbor`, and non-failing fallback when session-facts is unavailable.
//
// VALIDATES: script.batch queries session-facts only when `next-hop self` is
// present, rewrites IPv6 peer `nhop self` to router-id while keeping IPv4
// `nhop self`, flushes both partitions, emits one `done`, caches across
// subsequent batches, invalidates on neighbor create/delete (v4 and v6), and
// never fails a batch when session-facts is unavailable.
// PREVENTS: redundant session-facts RPCs on normal routes, stale router-ID
// caches after dynamic peer create/delete, or breaking mock dispatchers.
func TestBridgerunAnnounceSelfIPv6QueriesRouterID(t *testing.T) {
	ctx := context.Background()

	initialFacts := json.RawMessage(`{"peers":[` +
		`{"live":true,"address":"` + testNHPeerV4 + `","state":"established","router-id":"` + testNHRIDA + `"},` +
		`{"live":true,"address":"` + testNHPeerV6A + `","state":"established","router-id":"` + testNHRIDA + `"}` +
		`]}`)

	afterCreateFacts := json.RawMessage(`{"peers":[` +
		`{"live":true,"address":"` + testNHPeerV4 + `","state":"established","router-id":"` + testNHRIDA + `"},` +
		`{"live":true,"address":"` + testNHPeerV6A + `","state":"established","router-id":"` + testNHRIDA + `"},` +
		`{"live":true,"address":"` + testNHPeerV6B + `","state":"established","router-id":"` + testNHRIDB + `"}` +
		`]}`)

	afterDeleteFacts := json.RawMessage(`{"peers":[` +
		`{"live":true,"address":"` + testNHPeerV4 + `","state":"established","router-id":"` + testNHRIDA + `"}` +
		`]}`)

	t.Run("lazy_lookup_rewrite_cache_reuse_and_invalidation", func(t *testing.T) {
		s := newTestScript()
		disp := &sessionFactsDispatcher{factsReply: initialFacts}

		// 1. Line without `next-hop self` makes zero session-facts queries.
		s.batch(ctx, disp, []string{"announce route 10.0.0.0/24 next-hop 192.0.2.5"})
		assert.Equal(t, 0, disp.sessionFactsCalls(), "routes without next-hop self must not query session-facts")
		assert.Equal(t, []string{
			testNHSendBGP + "*" + testNHUpdateTextNHop + "192.0.2.5 nlri add 10.0.0.0/24",
			testNHReqPeer + "*" + testNHFlushSuffix,
		}, disp.takeCommands())
		assert.Equal(t, testNHDone, drainControlAnswers(s))

		// 2. First `next-hop self` batch queries session-facts once, splits IPv4 and
		// IPv6 peers, flushes both, and answers with exactly one done.
		s.batch(ctx, disp, []string{"announce route 10.1.0.0/24 next-hop self"})
		assert.Equal(t, 1, disp.sessionFactsCalls())
		assert.Equal(t, []string{
			testSessionFactsCmd,
			testNHSendBGP + testNHPeerV4 + testNHUpdateTextNHop + "self nlri add 10.1.0.0/24",
			testNHSendBGP + testNHPeerV6A + testNHUpdateTextNHop + testNHRIDA + " nlri add 10.1.0.0/24",
			testNHReqPeer + testNHPeerV4 + testNHFlushSuffix,
			testNHReqPeer + testNHPeerV6A + testNHFlushSuffix,
		}, disp.takeCommands())
		assert.Equal(t, testNHDone, drainControlAnswers(s))

		// 3. Second `next-hop self` batch reuses cached router-IDs with zero new RPCs.
		s.batch(ctx, disp, []string{"announce route 10.2.0.0/24 next-hop self"})
		assert.Equal(t, 1, disp.sessionFactsCalls(), "cached router-IDs must be reused across batches")
		assert.Equal(t, []string{
			testNHSendBGP + testNHPeerV4 + testNHUpdateTextNHop + "self nlri add 10.2.0.0/24",
			testNHSendBGP + testNHPeerV6A + testNHUpdateTextNHop + testNHRIDA + " nlri add 10.2.0.0/24",
			testNHReqPeer + testNHPeerV4 + testNHFlushSuffix,
			testNHReqPeer + testNHPeerV6A + testNHFlushSuffix,
		}, disp.takeCommands())
		assert.Equal(t, testNHDone, drainControlAnswers(s))

		// 4. `create neighbor` invalidates the cache so the next `next-hop self`
		// batch re-queries session-facts and picks up the newly created IPv6 peer.
		disp.setFacts(afterCreateFacts)
		s.batch(ctx, disp, []string{
			"create neighbor " + testNHPeerV6B + " local-address 2001:db8::10 local-as 65001 peer-as 65002",
		})
		_ = disp.takeCommands()
		assert.Equal(t, testNHDone, drainControlAnswers(s))

		s.batch(ctx, disp, []string{
			"neighbor " + testNHPeerV6B + " announce route 10.3.0.0/24 next-hop self",
		})
		assert.Equal(t, 2, disp.sessionFactsCalls(), "create neighbor must invalidate the router-ID cache")
		assert.Equal(t, []string{
			testSessionFactsCmd,
			testNHSendBGP + testNHPeerV6B + testNHUpdateTextNHop + testNHRIDB + " nlri add 10.3.0.0/24",
			testNHReqPeer + testNHPeerV6B + testNHFlushSuffix,
		}, disp.takeCommands())
		assert.Equal(t, testNHDone, drainControlAnswers(s))

		// 5. `delete neighbor` invalidates the cache so subsequent unscoped
		// `next-hop self` reflects the remaining IPv4-only peer set.
		disp.setFacts(afterDeleteFacts)
		s.batch(ctx, disp, []string{"delete neighbor " + testNHPeerV6A})
		_ = disp.takeCommands()
		assert.Equal(t, testNHDone, drainControlAnswers(s))

		s.batch(ctx, disp, []string{"announce route 10.4.0.0/24 next-hop self"})
		assert.Equal(t, 3, disp.sessionFactsCalls(), "delete neighbor must invalidate the router-ID cache")
		assert.Equal(t, []string{
			testSessionFactsCmd,
			testNHSendBGP + "*" + testNHUpdateTextNHop + "self nlri add 10.4.0.0/24",
			testNHReqPeer + "*" + testNHFlushSuffix,
		}, disp.takeCommands())
		assert.Equal(t, testNHDone, drainControlAnswers(s))
	})

	t.Run("v6_peer_create_and_delete_invalidate_cache", func(t *testing.T) {
		s := newTestScript()
		disp := &sessionFactsDispatcher{factsReply: initialFacts}

		s.batch(ctx, disp, []string{"peer * announce route 10.1.0.0/24 next-hop self"})
		require.Equal(t, 1, disp.sessionFactsCalls())
		_ = disp.takeCommands()
		assert.Equal(t, testNHDone, drainControlAnswers(s))

		disp.setFacts(afterCreateFacts)
		s.batch(ctx, disp, []string{
			"peer create " + testNHPeerV6B + " local-address 2001:db8::10 local-as 65001 peer-as 65002",
		})
		_ = disp.takeCommands()
		assert.Equal(t, testNHDone, drainControlAnswers(s))

		s.batch(ctx, disp, []string{"peer " + testNHPeerV6B + " announce route 10.2.0.0/24 next-hop self"})
		assert.Equal(t, 2, disp.sessionFactsCalls())
		assert.Contains(t, disp.takeCommands(),
			testNHSendBGP+testNHPeerV6B+testNHUpdateTextNHop+testNHRIDB+" nlri add 10.2.0.0/24")
		assert.Equal(t, testNHDone, drainControlAnswers(s))

		disp.setFacts(afterDeleteFacts)
		s.batch(ctx, disp, []string{"peer delete " + testNHPeerV6B})
		_ = disp.takeCommands()
		assert.Equal(t, testNHDone, drainControlAnswers(s))

		s.batch(ctx, disp, []string{"peer * announce route 10.3.0.0/24 next-hop self"})
		assert.Equal(t, 3, disp.sessionFactsCalls())
		assert.Equal(t, testNHDone, drainControlAnswers(s))
	})

	t.Run("session_facts_unavailable_does_not_fail_batch", func(t *testing.T) {
		s := newTestScript()
		disp := &sessionFactsDispatcher{factsErr: errors.New("session-facts unsupported")}

		s.batch(ctx, disp, []string{"neighbor " + testNHPeerV4 + " announce route 10.5.0.0/24 next-hop self"})
		assert.Equal(t, 1, disp.sessionFactsCalls())
		assert.Equal(t, []string{
			testSessionFactsCmd,
			testNHSendBGP + testNHPeerV4 + testNHUpdateTextNHop + "self nlri add 10.5.0.0/24",
			testNHReqPeer + testNHPeerV4 + testNHFlushSuffix,
		}, disp.takeCommands())
		assert.Equal(t, testNHDone, drainControlAnswers(s))
	})
}
