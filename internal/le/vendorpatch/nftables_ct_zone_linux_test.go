//go:build linux

// Design: docs/contributing/patching-the-standard-library.md -- vendored nftables ct zone direction fix

package vendorpatch

import (
	"encoding/binary"
	"testing"

	"github.com/google/nftables"
	"github.com/google/nftables/expr"
	"github.com/mdlayher/netlink"
	"golang.org/x/sys/unix"
)

// VALIDATES: expr.Ct marshals 1-byte NLA_U8 NFTA_CT_DIRECTION for CtKeyZONE,
// preserves 4-byte tuple-key direction marshaling, rejects direction overflow,
// and unmarshals NFTA_CT_SREG and both 1-byte and 4-byte NFTA_CT_DIRECTION.
// PREVENTS: ct original zone set rules failing netlink validation or reading
// back with Register = 0, SourceRegister = false, or an attribute-length error.
func TestCtZoneDirectionMarshalAndRoundTrip(t *testing.T) {
	cases := []struct {
		name           string
		fam            byte
		want           expr.Ct
		wantDirAttr    bool
		wantDirAttrLen int
	}{
		{
			name:           "set ct original zone",
			fam:            byte(unix.NFPROTO_INET),
			want:           expr.Ct{Register: 1, SourceRegister: true, Key: expr.CtKeyZONE, Direction: 0},
			wantDirAttr:    true,
			wantDirAttrLen: 1,
		},
		{
			name:           "set ct reply zone",
			fam:            byte(unix.NFPROTO_INET),
			want:           expr.Ct{Register: 1, SourceRegister: true, Key: expr.CtKeyZONE, Direction: 1},
			wantDirAttr:    true,
			wantDirAttrLen: 1,
		},
		{
			name:           "load ct original zone",
			fam:            byte(unix.NFPROTO_INET),
			want:           expr.Ct{Register: 2, SourceRegister: false, Key: expr.CtKeyZONE, Direction: 0},
			wantDirAttr:    true,
			wantDirAttrLen: 1,
		},
		{
			name:        "set ct mark omits direction",
			fam:         byte(unix.NFPROTO_INET),
			want:        expr.Ct{Register: 1, SourceRegister: true, Key: expr.CtKeyMARK},
			wantDirAttr: false,
		},
		{
			name:           "tuple src reply keeps existing encoding",
			fam:            byte(unix.NFPROTO_INET),
			want:           expr.Ct{Register: 1, SourceRegister: false, Key: expr.CtKeySRC, Direction: 1},
			wantDirAttr:    true,
			wantDirAttrLen: 4,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data, err := expr.MarshalExprData(tc.fam, &tc.want)
			if err != nil {
				t.Fatalf("MarshalExprData: %v", err)
			}

			sawDir := false
			ad, err := netlink.NewAttributeDecoder(data)
			if err != nil {
				t.Fatalf("NewAttributeDecoder: %v", err)
			}
			ad.ByteOrder = binary.BigEndian
			for ad.Next() {
				if ad.Type() == unix.NFTA_CT_DIRECTION {
					sawDir = true
					raw := ad.Bytes()
					if len(raw) != tc.wantDirAttrLen {
						t.Fatalf("NFTA_CT_DIRECTION byte len = %d, want %d", len(raw), tc.wantDirAttrLen)
					}
				}
			}
			if err := ad.Err(); err != nil {
				t.Fatalf("AttributeDecoder: %v", err)
			}
			if sawDir != tc.wantDirAttr {
				t.Fatalf("NFTA_CT_DIRECTION present = %v, want %v", sawDir, tc.wantDirAttr)
			}

			var got expr.Ct
			if err := expr.Unmarshal(tc.fam, data, &got); err != nil {
				t.Fatalf("Unmarshal: %v", err)
			}
			if got != tc.want {
				t.Fatalf("round-trip = %+v, want %+v", got, tc.want)
			}
		})
	}

	t.Run("unmarshal kernel 1-byte direction on tuple key", func(t *testing.T) {
		raw, err := netlink.MarshalAttributes([]netlink.Attribute{
			{Type: unix.NFTA_CT_KEY, Data: binary.BigEndian.AppendUint32(nil, uint32(expr.CtKeySRC))},
			{Type: unix.NFTA_CT_DREG, Data: binary.BigEndian.AppendUint32(nil, 1)},
			{Type: unix.NFTA_CT_DIRECTION, Data: []byte{1}},
		})
		if err != nil {
			t.Fatalf("MarshalAttributes: %v", err)
		}
		var got expr.Ct
		if err := expr.Unmarshal(byte(unix.NFPROTO_INET), raw, &got); err != nil {
			t.Fatalf("Unmarshal: %v", err)
		}
		if got.Key != expr.CtKeySRC || got.Register != 1 || got.SourceRegister || got.Direction != 1 {
			t.Fatalf("got = %+v, want CtKeySRC DREG=1 Direction=1", got)
		}
	})

	t.Run("reject direction overflow on marshal", func(t *testing.T) {
		over := expr.Ct{Register: 1, SourceRegister: true, Key: expr.CtKeyZONE, Direction: 256}
		if _, err := expr.MarshalExprData(byte(unix.NFPROTO_INET), &over); err == nil {
			t.Fatal("MarshalExprData succeeded for Direction=256, want error")
		}
	})

	t.Run("reject invalid direction length on unmarshal", func(t *testing.T) {
		raw, err := netlink.MarshalAttributes([]netlink.Attribute{
			{Type: unix.NFTA_CT_KEY, Data: binary.BigEndian.AppendUint32(nil, uint32(expr.CtKeyZONE))},
			{Type: unix.NFTA_CT_SREG, Data: binary.BigEndian.AppendUint32(nil, 1)},
			{Type: unix.NFTA_CT_DIRECTION, Data: []byte{0, 1}},
		})
		if err != nil {
			t.Fatalf("MarshalAttributes: %v", err)
		}
		var got expr.Ct
		if err := expr.Unmarshal(byte(unix.NFPROTO_INET), raw, &got); err == nil {
			t.Fatal("Unmarshal succeeded for 2-byte NFTA_CT_DIRECTION, want error")
		}
	})
}

// VALIDATES: google/nftables Conn.GetRules decodes *expr.Ct rules setting
// directional conntrack zones over netlink with SourceRegister, Register, Key,
// and Direction intact.
// PREVENTS: Conn.GetRules readback dropping NFTA_CT_SREG or rejecting 1-byte
// NFTA_CT_DIRECTION during table audit.
func TestGoogleNftablesCtZoneRuleReadback(t *testing.T) {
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

	tbl := &nftables.Table{Name: "ze_vrf_conntrack", Family: nftables.TableFamilyINet}
	ch := &nftables.Chain{Name: "prerouting", Table: tbl}
	wantImm := &expr.Immediate{Register: 1, Data: []byte{0xe9, 0x03}}
	wantCt := &expr.Ct{Register: 1, SourceRegister: true, Key: expr.CtKeyZONE, Direction: 0}
	conn.AddRule(&nftables.Rule{
		Table: tbl,
		Chain: ch,
		Exprs: []expr.Any{wantImm, wantCt},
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
		t.Fatalf("decoded %d expressions (%#v), want 2", len(rules[0].Exprs), rules[0].Exprs)
	}

	gotCt, ok := rules[0].Exprs[1].(*expr.Ct)
	if !ok {
		t.Fatalf("expr[1] = %T, want *expr.Ct", rules[0].Exprs[1])
	}
	if *gotCt != *wantCt {
		t.Errorf("Ct = %+v, want %+v", *gotCt, *wantCt)
	}
}
