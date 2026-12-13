package fixture

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: the type kind rejects the bad token before command dispatch,
// names a known type and suggests a type in the list.
// PREVENTS: a failed connection, a handler verdict or a substring of a
// different registered type from passing the live refusal check.
func TestInterfaceTypeRefusal09(t *testing.T) {
	t.Parallel()
	const message = "unknown interface type bogus\nRegistered interface types are bridge, device\nfix: show interface | limit type bridge"
	refused := func(reason string) commandResult09 {
		return commandResult09{err: &rpc.RPCCallError{Message: reason}}
	}
	if err := checkInterfaceTypeRefusal09(refused(message), "bogus", "DEVICE"); err != nil {
		t.Fatal(err)
	}
	for name, result := range map[string]commandResult09{
		"no answer":    {},
		"transport":    {err: errors.New(message)},
		"handler":      {status: statusError, err: refused(message).err},
		"success":      {status: statusDone, err: refused(message).err},
		"wrong token":  refused(strings.Replace(message, "bogus", "other", 1)),
		"partial type": refused(strings.Replace(message, "device", "device2", 1)),
		"missing fix":  refused(strings.Split(message, "\nfix:")[0]),
		"bad fix":      refused(strings.TrimSuffix(message, "bridge") + "bogus"),
	} {
		if err := checkInterfaceTypeRefusal09(result, "bogus", "device"); err == nil {
			t.Errorf("%s passed the rejection check", name)
		}
	}
	timeout := commandResult09{err: context.DeadlineExceeded}
	if err := checkInterfaceTypeRefusal09(timeout, "bogus", "device"); !errors.Is(err, timeout.err) {
		t.Errorf("refusal check lost the transport timeout: %v", err)
	}
}

func TestPluginFixture09RemoveMED(t *testing.T) {
	body, err := hex.DecodeString("0000001b4001010040020602010000fde94003040101010180040400000064180a3e00")
	if err != nil {
		t.Fatal(err)
	}
	got, changed, err := removeMED09(body)
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("MED attribute was not found")
	}
	want, err := hex.DecodeString("000000144001010040020602010000fde940030401010101180a3e00")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("stripped UPDATE body = %x, want %x", got, want)
	}
}

func TestPluginFixture09L2TPControlRoundTrip(t *testing.T) {
	packet := l2tpControl09(0x1234, 0x5678, 3, 2,
		l2tpAVP09(true, 0, l2tpUint1609(12)),
		l2tpAVP09(true, 24, l2tpUint3209(10_000_000)),
	)
	if got := len(packet); got != int(packet[3]) {
		t.Fatalf("packet length = %d, header length = %d", got, packet[3])
	}
	avps := l2tpParse09(packet)
	if got := avps[0]; !bytes.Equal(got, []byte{0, 12}) {
		t.Fatalf("message-type AVP = %x, want 000c", got)
	}
	if got := avps[24]; !bytes.Equal(got, []byte{0, 0x98, 0x96, 0x80}) {
		t.Fatalf("connect-speed AVP = %x, want 00989680", got)
	}
}

// A visible SCCRP row is not yet the established tunnel promised by the CLI
// fixture. Fake time drives its normal polling interval and attempt bound.
func TestPluginFixture09WaitsForEstablishedTunnel(t *testing.T) {
	t.Parallel()
	tunnel := func(host string, localTID, remoteTID int, state string) commandResult09 {
		return commandResult09{status: statusDone, data: map[string]any{"tunnels": []any{map[string]any{
			"peer-hostname": host, "local-tid": float64(localTID), "remote-tid": float64(remoteTID), fieldState: state,
		}}}, text: state}
	}
	waiting := tunnel(hostnamePyPeer, 4021, 291, "wait-ctl-conn")
	established := tunnel(hostnamePyPeer, 4021, 291, stateEstablished)
	empty := commandResult09{status: statusDone, data: map[string]any{"tunnels": []any{}}, text: "[]"}
	two := commandResult09{status: statusDone, data: map[string]any{"tunnels": []any{
		l2tpRows09(established.data, "tunnels")[0], l2tpRows09(waiting.data, "tunnels")[0],
	}}}
	refused := commandResult09{status: statusError, data: established.data, text: "query refused"}
	failed := commandResult09{status: statusDone, data: established.data, text: "connection closed", err: errors.New("connection closed")}
	for _, tc := range []struct {
		name    string
		replies []commandResult09
		calls   int
		wantErr string
	}{
		{"transition", []commandResult09{empty, waiting, established}, 3, ""},
		{"already established", []commandResult09{established}, 1, ""},
		{"wrong peer", []commandResult09{tunnel("other", 4021, 291, stateEstablished), established}, 1, "peer-hostname=other"},
		{"wrong remote ID", []commandResult09{tunnel(hostnamePyPeer, 4021, 292, stateEstablished)}, 1, "remote-tid=292"},
		{"no local ID", []commandResult09{tunnel(hostnamePyPeer, 0, 291, stateEstablished)}, 1, "invalid local-tid 0"},
		{"replacement", []commandResult09{waiting, tunnel(hostnamePyPeer, 4000, 291, stateEstablished)}, 2, "tunnel 4021 was replaced by 4000"},
		{"closed", []commandResult09{tunnel(hostnamePyPeer, 4021, 291, "closed"), established}, 1, "unexpected tunnel state"},
		{"multiple tunnels", []commandResult09{two}, 1, "got 2 tunnels"},
		{"empty", []commandResult09{empty}, 100, "reply=[]"},
		{"never established", []commandResult09{waiting}, 100, "reply=wait-ctl-conn"},
		{"query refused", []commandResult09{refused}, 100, "reply=query refused"},
		{"query failed", []commandResult09{failed}, 100, "reply=connection closed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				started := time.Now()
				calls := 0
				err := waitEstablishedTunnel09(t.Context(), func() commandResult09 {
					reply := tc.replies[min(calls, len(tc.replies)-1)]
					calls++
					return reply
				})
				if calls != tc.calls {
					t.Fatalf("query count = %d, want %d", calls, tc.calls)
				}
				if elapsed := time.Since(started); elapsed != time.Duration(tc.calls-1)*100*time.Millisecond {
					t.Fatalf("poll elapsed %v for %d queries", elapsed, calls)
				}
				if tc.wantErr == "" {
					if err != nil {
						t.Fatalf("established peer refused: %v", err)
					}
					return
				}
				if err == nil {
					t.Fatalf("accepted %s", tc.name)
				}
				if !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error = %v, want %q", err, tc.wantErr)
				}
			})
		})
	}
}

func TestPluginFixture09TunnelWaitObeysContext(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer cancel()
		calls := 0
		err := waitEstablishedTunnel09(ctx, func() commandResult09 {
			calls++
			return commandResult09{status: statusDone, data: map[string]any{"tunnels": []any{}}}
		})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("tunnel wait returned %v, want context deadline", err)
		}
		if calls != 1 {
			t.Fatalf("queried %d times across a deadline shorter than one interval", calls)
		}
	})
}
