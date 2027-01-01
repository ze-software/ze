// VALIDATES: spec-ipsec-rules-outlive-ze-in-vpp AC-10 and AC-12, the numbers alone: Ze's
// SPD and SAs have Ze's numbers, a new SA never takes the number of one that is there,
// and the range has an end.
// PREVENTS: rules in VPP that the next ze cannot tell from those of somebody else, and a
// refusal of VPP that reaches the operator under the wrong doctor code.

//go:build ze_vpp

package dataplane

import (
	"errors"
	"math"
	"net/netip"
	"testing"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/ipsec"
)

// liveAnswerChannel answers a refusal as a live GoVPP channel does: the retval is the
// error of ReceiveReply. The fake below it leaves the retval in the reply alone.
type liveAnswerChannel struct{ *policyBindChannel }

func (c liveAnswerChannel) SendRequest(msg api.Message) api.RequestCtx {
	return liveAnswerRequest{c.policyBindChannel.SendRequest(msg)}
}

type liveAnswerRequest struct{ api.RequestCtx }

func (r liveAnswerRequest) ReceiveReply(reply api.Message) error {
	if err := r.RequestCtx.ReceiveReply(reply); err != nil {
		return err
	}
	switch m := reply.(type) {
	case *ipsec.IpsecSpdAddDelReply:
		return api.RetvalToVPPApiError(m.Retval)
	case *ipsec.IpsecSpdEntryAddDelV2Reply:
		return api.RetvalToVPPApiError(m.Retval)
	case *ipsec.IpsecInterfaceAddDelSpdReply:
		return api.RetvalToVPPApiError(m.Retval)
	case *ipsec.IpsecSadEntryAddDelV3Reply:
		return api.RetvalToVPPApiError(m.Retval)
	}
	panic("no retval to read in " + reply.GetMessageName())
}

// newNumbersBackend answers a backend whose WAN interface "wan0" is number 3.
func newNumbersBackend(live bool) (*vppBackend, *policyBindChannel) {
	b, ch := newPolicyBindBackend(
		func(string) (uint32, error) { return 3, nil },
		func(string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("192.0.2.1")}, nil
		},
	)
	if live {
		b.ch = liveAnswerChannel{ch}
	}
	return b, ch
}

func testNumberedSA(spi uint32) SAParams {
	return testSA(spi, "198.51.100.1", "192.0.2.1", SADirIn)
}

// sadIDsSent lists the numbers of the SAs that Ze asked VPP to add, in order.
func sadIDsSent(ch *policyBindChannel) []uint32 {
	var ids []uint32
	for _, msg := range ch.sent {
		if m, ok := msg.(*ipsec.IpsecSadEntryAddDelV3); ok && m.IsAdd {
			ids = append(ids, m.Entry.SadID)
		}
	}
	return ids
}

// METHOD: each case puts SAs in VPP, installs one, and reads the number Ze sent.
func TestZesNumbersInVPP(t *testing.T) {
	t.Run("a new VPP", func(t *testing.T) {
		b, ch := newNumbersBackend(true)
		if err := b.SetPolicyInterface("wan0"); err != nil {
			t.Fatalf("bind: %v", err)
		}
		if len(ch.spds) != 1 || ch.spds[0] != VPPSPDID {
			t.Errorf("VPP holds the SPDs %v, want %d alone", ch.spds, VPPSPDID)
		}
		for i := range uint32(2) {
			if err := b.InstallSA(testNumberedSA(0x100 + i)); err != nil {
				t.Fatalf("SA %d: %v", i, err)
			}
		}
		if got := sadIDsSent(ch); len(got) != 2 || got[0] != VPPSADIDFirst || got[1] != VPPSADIDFirst+1 {
			t.Errorf("the SAs have the numbers %v, want %d and the next one", got, VPPSADIDFirst)
		}
	})

	for _, tt := range []struct {
		name string
		held []uint32
		want uint32
	}{
		{"beside old SAs of Ze", []uint32{VPPSADIDFirst + 9, VPPSADIDFirst}, VPPSADIDFirst + 10},
		{"beside SAs on both sides of the range", []uint32{0, VPPSADIDFirst - 1, VPPSADIDLast + 1, math.MaxUint32}, VPPSADIDFirst},
		{"beside both", []uint32{VPPSADIDLast + 1, VPPSADIDFirst + 4, 7}, VPPSADIDFirst + 5},
		{"the last number", []uint32{VPPSADIDLast - 1}, VPPSADIDLast},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b, ch := newNumbersBackend(true)
			ch.sads = tt.held
			if err := b.InstallSA(testNumberedSA(0x100)); err != nil {
				t.Fatalf("InstallSA: %v", err)
			}
			if got := sadIDsSent(ch); len(got) != 1 || got[0] != tt.want {
				t.Errorf("the SA has the number %v, want %d", got, tt.want)
			}
		})
	}

	t.Run("the range is used up", func(t *testing.T) {
		b, ch := newNumbersBackend(true)
		ch.sads = []uint32{VPPSADIDLast}
		if err := b.InstallSA(testNumberedSA(0x100)); err == nil {
			t.Error("an SA was installed although the last number is in use")
		}
		if len(ch.sent) != 0 || len(b.sadIDs) != 0 {
			t.Errorf("VPP got %d messages and %d SAs are recorded, want none", len(ch.sent), len(b.sadIDs))
		}
	})

	t.Run("the counter reaches the end", func(t *testing.T) {
		b, ch := newNumbersBackend(true)
		ch.sads = []uint32{VPPSADIDLast - 1}
		if err := b.InstallSA(testNumberedSA(0x100)); err != nil {
			t.Fatalf("the last number: %v", err)
		}
		if err := b.InstallSA(testNumberedSA(0x101)); err == nil {
			t.Error("an SA was installed past the last number")
		}
		if got := sadIDsSent(ch); len(got) != 1 {
			t.Errorf("Ze sent the numbers %v, want the last one alone", got)
		}
	})

	t.Run("a person takes a number while ze runs", func(t *testing.T) {
		b, ch := newNumbersBackend(true)
		ch.retvalFor = func(msg api.Message) int32 {
			if m, ok := msg.(*ipsec.IpsecSadEntryAddDelV3); ok && m.IsAdd && m.Entry.SadID == VPPSADIDFirst {
				return int32(api.ENTRY_ALREADY_EXISTS)
			}
			return 0
		}
		if err := b.InstallSA(testNumberedSA(0x100)); err == nil {
			t.Error("the SA that VPP refused counts as installed")
		}
		if err := b.InstallSA(testNumberedSA(0x101)); err != nil {
			t.Fatalf("the next SA: %v", err)
		}
		if got := sadIDsSent(ch); len(got) != 2 || got[1] != VPPSADIDFirst+1 {
			t.Errorf("Ze sent the numbers %v, want the second one free", got)
		}
	})
}

// METHOD: VPP refuses Ze's SPD number, or the bind, in both forms that a refusal has. Ze
// names the conflict, leaves that SPD alone, and succeeds once it is gone.
func TestVPPHeldSPDIsAConflict(t *testing.T) {
	for _, tt := range []struct {
		name    string
		live    bool
		refuses func(api.Message) bool
		answer  api.VPPApiError
		sent    int
	}{
		{"number in use, live", true, isSPDAdd, api.ENTRY_ALREADY_EXISTS, 1},
		{"number in use, retval alone", false, isSPDAdd, api.ENTRY_ALREADY_EXISTS, 1},
		{"interface in use, live", true, isSPDBind, api.SYSCALL_ERROR_2, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b, ch := newNumbersBackend(tt.live)
			ch.retvalFor = func(msg api.Message) int32 {
				if tt.refuses(msg) {
					return int32(tt.answer)
				}
				return 0
			}
			if err := b.SetPolicyInterface("wan0"); !errors.Is(err, ErrPolicyInterfaceSPDConflict) {
				t.Errorf("the bind answers %v, want ErrPolicyInterfaceSPDConflict", err)
			}
			if tt.sent != 0 && len(ch.sent) != tt.sent {
				t.Errorf("VPP got %d messages, want the refused one alone", len(ch.sent))
			}
			if b.spdID != 0 || len(ch.spds) != 0 || len(ch.spdEntries) != 0 {
				t.Errorf("after the conflict Ze holds SPD %d, and VPP %d SPDs and %d entries of Ze", b.spdID, len(ch.spds), len(ch.spdEntries))
			}

			ch.retvalFor = nil
			if err := b.SetPolicyInterface("wan0"); err != nil {
				t.Errorf("the bind after the conflict is gone: %v", err)
			}
		})
	}
}

func isSPDAdd(msg api.Message) bool {
	m, ok := msg.(*ipsec.IpsecSpdAddDel)
	return ok && m.IsAdd
}

func isSPDBind(msg api.Message) bool {
	m, ok := msg.(*ipsec.IpsecInterfaceAddDelSpd)
	return ok && m.IsAdd
}

// METHOD: VPP lists its SPDs before the add, makes the SPD, and then gives no list of them. Ze
// takes it back, because VPP would refuse its number to every later try.
func TestVPPUnconfirmedSPDIsTakenBack(t *testing.T) {
	b, ch := newNumbersBackend(true)
	made := 0
	ch.retvalFor = func(msg api.Message) int32 {
		if isSPDAdd(msg) {
			made++
			ch.dumpErr = map[string]error{(&ipsec.IpsecSpdsDump{}).GetMessageName(): errors.New("no answer")}
		}
		return 0
	}
	if err := b.SetPolicyInterface("wan0"); err == nil {
		t.Fatal("the bind succeeded although VPP confirmed no SPD")
	}
	if made != 1 {
		t.Fatalf("Ze sent %d adds of its SPD, want one that VPP does not confirm", made)
	}
	if len(ch.spds) != 0 || b.spdID != 0 {
		t.Errorf("VPP keeps the SPDs %v and Ze holds %d, want none", ch.spds, b.spdID)
	}
	ch.retvalFor, ch.dumpErr = nil, nil
	if err := b.SetPolicyInterface("wan0"); err != nil {
		t.Errorf("the next try: %v", err)
	}
}
