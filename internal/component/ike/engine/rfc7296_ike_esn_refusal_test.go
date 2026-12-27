// Design: docs/architecture/ike/ipsec-14-responder.md -- IKE_SA_INIT and IKE SA rekey proposal selection
// Related: rfc7296_transformtype_test.go -- crypto.NegotiateIKE unit tests for foreign Transform Types
//
// VALIDATES: handleSAInitRequest (over UDP loopback) and acceptIKERekeyOffer refuse any
// IKE_SA proposal carrying Transform Type 5 (ESN, RFC 7296 Sections 3.3.2, 3.3.3, 3.3.6),
// log ErrTransformTypeNotUnderstood, send NO_PROPOSAL_CHOSEN when no clean proposal remains,
// and fall back to Proposal 2 when a clean proposal follows in the same SA payload.
// PREVENTS: silent acceptance or silent error dropping when a peer sends ESN inside an IKE
// proposal, or failing an SA payload whose subsequent proposals omit Type 5.
package engine

import (
	"bytes"
	"errors"
	"log/slog"
	"net"
	"strings"
	"testing"

	ikecrypto "github.com/ze-software/ze/internal/component/ike/crypto"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/component/ike/wire"
)

func ikeESNAppendType5(p wire.Proposal, esnID uint16) wire.Proposal {
	cp := p
	cp.Transforms = append(append([]wire.Transform(nil), p.Transforms...), wire.Transform{
		Type: wire.TransformTypeESN,
		ID:   esnID,
	})
	return cp
}

func ikeESNEncodeSAInitWithProposals(t *testing.T, baseRaw []byte, props []wire.Proposal) []byte {
	t.Helper()
	msg := parseMsg(t, baseRaw)
	for i, pe := range msg.Payloads {
		if _, ok := pe.Payload.(*wire.PayloadSA); ok {
			msg.Payloads[i].Payload = &wire.PayloadSA{Proposals: props}
			break
		}
	}
	buf := make([]byte, 4096)
	n, err := msg.CheckedWriteTo(buf, 0)
	if err != nil {
		t.Fatalf("CheckedWriteTo modified IKE_SA_INIT: %v", err)
	}
	return buf[:n]
}

// RFC requirement: RFC7296-3.3.2-1 negative -- Transform Type 5 (ESN) is for AH and ESP only;
// an IKE_SA_INIT whose sole proposal carries ESN (ID 0 or 1) is refused with NO_PROPOSAL_CHOSEN
// and ErrTransformTypeNotUnderstood logged.
// RFC requirement: RFC7296-3.3.6-4 positive -- when Proposal 1 carries ESN and Proposal 2 omits
// Type 5, handleSAInitRequest skips Proposal 1 and accepts Proposal 2.
func TestResponderRefusesIKESAProposalWithESN(t *testing.T) {
	iniPeer, respPeer := responderTestPeers(ipsec.AuthPreSharedSecret, "ike-esn-psk")
	ikeGroup := testIKEGroup()
	espGroup := testESPGroup()

	runCase := func(t *testing.T, mutate func(base []wire.Proposal) []wire.Proposal) (SAState, *wire.Message, string) {
		t.Helper()
		var logBuf bytes.Buffer
		log := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug}))

		peerTr, myTr := rtxPeerLink(t)
		remote, ok := peerTr.LocalAddr().(*net.UDPAddr)
		if !ok {
			t.Fatal("peer transport local address is not *net.UDPAddr")
		}

		ini, err := newInitiatorSA("ze", iniPeer, ikeGroup, espGroup)
		if err != nil {
			t.Fatalf("newInitiatorSA: %v", err)
		}
		raw := buildSAInitRequest(ini, ikeGroup)
		msg := parseMsg(t, raw)
		saPayload := pnmSAPayload(t, msg.Payloads)
		raw = ikeESNEncodeSAInitWithProposals(t, raw, mutate(saPayload.Proposals))

		resp, err := newResponderSA("ze", respPeer, ikeGroup, espGroup, ini.InitiatorSPI)
		if err != nil {
			t.Fatalf("newResponderSA: %v", err)
		}
		handleSAInitRequest(resp, parseMsg(t, raw), raw, myTr, remote, log)
		rawReply := rtxRecv(t, peerTr)
		if rawReply == nil {
			t.Fatalf("no UDP reply arrived at peerTr (state=%v, logs=%s)", resp.State, logBuf.String())
		}
		reply := parseMsg(t, rawReply)
		return resp.State, reply, logBuf.String()
	}

	// Negative cases: sole proposal carries Transform Type 5 (ESN ID 0 and ESN ID 1).
	for _, tc := range []struct {
		name  string
		esnID uint16
	}{
		{name: "esn-0", esnID: 0},
		{name: "esn-1", esnID: 1},
	} {
		t.Run("refused-"+tc.name, func(t *testing.T) {
			state, reply, logged := runCase(t, func(base []wire.Proposal) []wire.Proposal {
				p := ikeESNAppendType5(base[0], tc.esnID)
				p.Number = 1
				return []wire.Proposal{p}
			})
			if state != StateDead {
				t.Errorf("responder state = %v, want dead", state)
			}
			if len(reply.Payloads) != 1 {
				t.Fatalf("reply payloads = %d, want 1 Notify", len(reply.Payloads))
			}
			notify, ok := reply.Payloads[0].Payload.(*wire.PayloadNotify)
			if !ok || notify.NotifyMsgType != wire.NotifyNoProposalChosen {
				t.Fatalf("reply = %T (%v), want NotifyNoProposalChosen", reply.Payloads[0].Payload, reply.Payloads[0].Payload)
			}
			wantCause := ikecrypto.ErrTransformTypeNotUnderstood.Error()
			if !strings.Contains(logged, wantCause) {
				t.Errorf("warn log = %q, want %q in error field", logged, wantCause)
			}
		})
	}

	// Positive control: unmodified offer without Type 5 succeeds with Proposal 1.
	t.Run("clean-control", func(t *testing.T) {
		state, reply, _ := runCase(t, func(base []wire.Proposal) []wire.Proposal {
			return base
		})
		if state != StateSAInitReceived {
			t.Fatalf("control state = %v, want sa-init-received", state)
		}
		saResp := pnmSAPayload(t, reply.Payloads)
		if len(saResp.Proposals) != 1 || saResp.Proposals[0].Number != 1 {
			t.Errorf("chosen control proposal = %+v, want Proposal 1", saResp.Proposals)
		}
	})

	// Fallback: Proposal 1 carries Type 5 (ESN), Proposal 2 is clean; responder selects Proposal 2.
	t.Run("fallback-to-proposal-2", func(t *testing.T) {
		state, reply, _ := runCase(t, func(base []wire.Proposal) []wire.Proposal {
			bad := ikeESNAppendType5(base[0], 1)
			bad.Number = 1
			good := base[0]
			good.Number = 2
			good.Transforms = append([]wire.Transform(nil), base[0].Transforms...)
			return []wire.Proposal{bad, good}
		})
		if state != StateSAInitReceived {
			t.Fatalf("fallback state = %v, want sa-init-received", state)
		}
		saResp := pnmSAPayload(t, reply.Payloads)
		if len(saResp.Proposals) != 1 || saResp.Proposals[0].Number != 2 {
			t.Errorf("chosen fallback proposal = %+v, want Proposal 2", saResp.Proposals)
		}
	})
}

// RFC requirement: RFC7296-3.3.6-4 negative & positive -- CREATE_CHILD_SA IKE SA rekey offers
// carrying Transform Type 5 (ESN) are rejected per-proposal via acceptIKERekeyOffer while later
// clean proposals succeed.
func TestResponderIKERekeyRefusesProposalWithESN(t *testing.T) {
	ikeGroup := testIKEGroup()
	local := buildIKEProposals(ikeGroup)
	base := buildWireIKEProposals(ikeGroup)[0]
	base.SPISize = 8
	base.SPI = []byte{1, 2, 3, 4, 5, 6, 7, 8}

	for _, esnID := range []uint16{0, 1} {
		bad := ikeESNAppendType5(base, esnID)
		bad.Number = 1
		if _, _, err := acceptIKERekeyOffer(&wire.PayloadSA{Proposals: []wire.Proposal{bad}}, local); !errors.Is(err, ikecrypto.ErrTransformTypeNotUnderstood) || !errors.Is(err, ikecrypto.ErrNoProposalChosen) {
			t.Errorf("rekey ESN ID %d err = %v, want ErrTransformTypeNotUnderstood wrapping ErrNoProposalChosen", esnID, err)
		}
	}

	bad := ikeESNAppendType5(base, 1)
	bad.Number = 1
	good := base
	good.Number = 2
	good.SPI = []byte{0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18}
	chosen, newSPI, err := acceptIKERekeyOffer(&wire.PayloadSA{Proposals: []wire.Proposal{bad, good}}, local)
	if err != nil {
		t.Fatalf("fallback acceptIKERekeyOffer unexpected error: %v", err)
	}
	if chosen.Number != 2 {
		t.Errorf("chosen proposal = %d, want 2", chosen.Number)
	}
	if !bytes.Equal(newSPI[:], good.SPI) {
		t.Errorf("chosen SPI = %x, want %x", newSPI, good.SPI)
	}
}
