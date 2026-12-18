//go:build linux

// Design: docs/contributing/patching-the-standard-library.md -- vendored nftables tproxy unmarshal fix

package vendorpatch

import (
	"testing"

	"github.com/google/nftables"
	"github.com/google/nftables/expr"
	"github.com/mdlayher/netlink"
	"golang.org/x/sys/unix"
)

// VALIDATES: expr.TProxy marshals NFTA_TPROXY_FAMILY as 4-byte big-endian u32
// and unmarshals it back without error across AF_INET, AF_INET6, and AF_UNSPEC.
// PREVENTS: ad.Uint8() failing on the 4-byte NFTA_TPROXY_FAMILY attribute
// during nftables rule readback.
func TestGoogleNftablesTProxyUnmarshalRoundTrip(t *testing.T) {
	cases := []struct {
		name string
		fam  byte
		want expr.TProxy
	}{
		{
			name: "inet ipv4 with addr and port",
			fam:  byte(unix.NFPROTO_INET),
			want: expr.TProxy{Family: unix.AF_INET, RegAddr: 1, RegPort: 2},
		},
		{
			name: "inet ipv6 port only",
			fam:  byte(unix.NFPROTO_INET),
			want: expr.TProxy{Family: unix.AF_INET6, RegAddr: 0, RegPort: 2},
		},
		{
			name: "ip table unspec family",
			fam:  byte(unix.NFPROTO_IPV4),
			want: expr.TProxy{Family: unix.AF_UNSPEC, RegAddr: 1, RegPort: 2},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data, err := expr.MarshalExprData(tc.fam, &tc.want)
			if err != nil {
				t.Fatalf("MarshalExprData: %v", err)
			}
			var got expr.TProxy
			if err := expr.Unmarshal(tc.fam, data, &got); err != nil {
				t.Fatalf("Unmarshal: %v", err)
			}
			if got.Family != tc.want.Family {
				t.Errorf("Family = %d, want %d", got.Family, tc.want.Family)
			}
			if got.RegAddr != tc.want.RegAddr {
				t.Errorf("RegAddr = %d, want %d", got.RegAddr, tc.want.RegAddr)
			}
			if got.RegPort != tc.want.RegPort {
				t.Errorf("RegPort = %d, want %d", got.RegPort, tc.want.RegPort)
			}
		})
	}
}

// VALIDATES: google/nftables Conn.GetRules decodes both *expr.Socket and
// *expr.TProxy expressions from rule messages over netlink via exprFromName and
// expr.Unmarshal.
// PREVENTS: exprFromName omitting "socket" or "tproxy" and silently dropping
// those expressions during rule readback.
func TestGoogleNftablesRuleReadbackDecodesSocketAndTProxy(t *testing.T) {
	const (
		newRuleType = netlink.HeaderType((unix.NFNL_SUBSYS_NFTABLES << 8) | unix.NFT_MSG_NEWRULE)
		getRuleType = netlink.HeaderType((unix.NFNL_SUBSYS_NFTABLES << 8) | unix.NFT_MSG_GETRULE)
	)

	var captured []netlink.Message
	conn, err := nftables.New(nftables.WithTestDial(func(reqs []netlink.Message) ([]netlink.Message, error) {
		for _, req := range reqs {
			// Test dialer only handles nftables new-rule and get-rule messages.
			//exhaustive:ignore
			switch req.Header.Type {
			case newRuleType:
				captured = append(captured, req)
				return []netlink.Message{{
					Header: netlink.Header{Type: netlink.Error},
					Data:   make([]byte, 4),
				}}, nil
			case getRuleType:
				return captured, nil
			}
		}
		return nil, nil
	}))
	if err != nil {
		t.Fatalf("nftables.New: %v", err)
	}

	tbl := &nftables.Table{Name: "ze_tproxy_test", Family: nftables.TableFamilyINet}
	ch := &nftables.Chain{Name: "prerouting", Table: tbl}
	wantSocket := &expr.Socket{Key: expr.SocketKeyTransparent, Register: 1}
	wantTProxy := &expr.TProxy{Family: unix.AF_INET, TableFamily: byte(nftables.TableFamilyINet), RegAddr: 1, RegPort: 2}
	conn.AddRule(&nftables.Rule{
		Table: tbl,
		Chain: ch,
		Exprs: []expr.Any{wantSocket, wantTProxy},
	})
	if err := conn.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if len(captured) != 1 {
		t.Fatalf("captured %d NEWRULE messages, want 1", len(captured))
	}

	rules, err := conn.GetRules(tbl, ch)
	if err != nil {
		t.Fatalf("GetRules: %v", err)
	}
	if len(rules) != 1 {
		t.Fatalf("GetRules returned %d rules, want 1", len(rules))
	}
	if len(rules[0].Exprs) != 2 {
		t.Fatalf("decoded %d expressions (%#v), want 2 (*expr.Socket and *expr.TProxy)", len(rules[0].Exprs), rules[0].Exprs)
	}

	gotSocket, ok := rules[0].Exprs[0].(*expr.Socket)
	if !ok {
		t.Fatalf("expr[0] = %T, want *expr.Socket", rules[0].Exprs[0])
	}
	if gotSocket.Key != wantSocket.Key {
		t.Errorf("Socket.Key = %d, want %d", gotSocket.Key, wantSocket.Key)
	}
	if gotSocket.Register != wantSocket.Register {
		t.Errorf("Socket.Register = %d, want %d", gotSocket.Register, wantSocket.Register)
	}

	gotTProxy, ok := rules[0].Exprs[1].(*expr.TProxy)
	if !ok {
		t.Fatalf("expr[1] = %T, want *expr.TProxy", rules[0].Exprs[1])
	}
	if gotTProxy.Family != wantTProxy.Family {
		t.Errorf("TProxy.Family = %d, want %d", gotTProxy.Family, wantTProxy.Family)
	}
	if gotTProxy.RegAddr != wantTProxy.RegAddr {
		t.Errorf("TProxy.RegAddr = %d, want %d", gotTProxy.RegAddr, wantTProxy.RegAddr)
	}
	if gotTProxy.RegPort != wantTProxy.RegPort {
		t.Errorf("TProxy.RegPort = %d, want %d", gotTProxy.RegPort, wantTProxy.RegPort)
	}
}
