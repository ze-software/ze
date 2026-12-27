// Design: docs/architecture/testing/interop.md -- fail-closed IKE SA ESN refusal checker tests.
// Related: ike_esn_refused.go -- checkIKEProposalESNRefused implementation.
package ipsec

import (
	"context"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/interoplab"
)

func ikeESNScriptedLab() *fakeCheckerLab {
	fake := scriptedLab()
	fake.peerLogs[swanPeer] = interoplab.LogResult{
		Available: true,
		Text:      "05[IKE] <ze-esn-only|1> received NO_PROPOSAL_CHOSEN notify error\n",
	}
	fake.peerLogs[zePeer] = interoplab.LogResult{
		Available: true,
		Text:      "level=WARN msg=\"ike: no acceptable proposal from initiator\" peer=swan error=\"NO_PROPOSAL_CHOSEN: proposal carries a transform type this protocol does not use\"\n",
	}
	fake.responses[fakeCommandKey(swanPeer, []string{cmdSwanctl, "--initiate", "--child", ikeESNOnlyChild})] = []interoplab.CommandResult{
		{ExitCode: 1, Stdout: "initiate failed: establishing IKE_SA failed, peer not responding"},
	}
	fake.answer(swanPeer, []string{cmdSwanctl, "--list-sas"},
		"",
		"ze-esn-fallback: #1, ESTABLISHED, IKEv2\n  "+ikeESNFallbackChild+": #1, reqid 1, INSTALLED, TUNNEL, ESP:AES_GCM_16-256\n",
	)
	fake.answer(zePeer, []string{"ip", xfrmCommand, "state"},
		"",
		"src 172.28.0.2 dst 172.28.0.3\n\tproto esp spi 0x11111111 reqid 1 mode tunnel\nsrc 172.28.0.3 dst 172.28.0.2\n\tproto esp spi 0x22222222 reqid 1 mode tunnel\n",
	)
	fake.answer(swanPeer, []string{cmdSwanctl, "--initiate", "--child", ikeESNFallbackChild},
		"initiate completed successfully\n",
	)
	fake.answer(swanPeer, []string{"ip", xfrmCommand, "state"},
		"src 172.28.0.2 dst 172.28.0.3\n\tproto esp spi 0x11111111 reqid 1 mode tunnel\nsrc 172.28.0.3 dst 172.28.0.2\n\tproto esp spi 0x22222222 reqid 1 mode tunnel\n",
	)
	fake.answer(zePeer, []string{"ip", "-s", xfrmCommand, "state"}, espDump(10, 500), espDump(20, 1000))
	fake.answer(swanPeer, []string{"ip", "-s", xfrmCommand, "state"}, espDump(10, 500), espDump(20, 1000))
	fake.answer(zePeer, []string{"ping", "-c", "4", "-W", "2", swanIP}, losslessPing(4))
	return fake
}

// VALIDATES: checkIKEProposalESNRefused is registered under ike-proposal-esn-refused,
// accepts a compliant refusal + fallback exchange, and rejects missing Ze log reason,
// unexpected SA establishment on ze-esn-only, or unexpected ESP XFRM state.
// PREVENTS: a vacuous checker passing when Ze accepts ESN in IKE or logs another cause.
func TestIKEProposalESNRefusedChecker(t *testing.T) {
	if _, ok := scenarioCheckers["ike-proposal-esn-refused"]; !ok {
		t.Fatal("scenarioCheckers missing ike-proposal-esn-refused")
	}

	t.Run("accepts compliant exchange", func(t *testing.T) {
		if err := checkIKEProposalESNRefused(t.Context(), checkerFixture(ikeESNScriptedLab())); err != nil {
			t.Fatalf("unexpected error on compliant exchange: %v", err)
		}
	})

	t.Run("rejects missing ErrTransformTypeNotUnderstood log", func(t *testing.T) {
		fake := ikeESNScriptedLab()
		fake.peerLogs[zePeer] = interoplab.LogResult{
			Available: true,
			Text:      "level=WARN msg=\"ike: no acceptable proposal from initiator\" peer=swan\n",
		}
		err := checkIKEProposalESNRefused(t.Context(), checkerFixture(fake))
		if err == nil || !strings.Contains(err.Error(), ikeESNRefusalLog) {
			t.Fatalf("err = %v, want missing log error referencing %q", err, ikeESNRefusalLog)
		}
	})

	t.Run("rejects unexpected ESTABLISHED SA after esn-only-child", func(t *testing.T) {
		fake := ikeESNScriptedLab()
		fake.answer(swanPeer, []string{cmdSwanctl, "--list-sas"},
			"ze-esn-only: #1, ESTABLISHED, IKEv2\n",
		)
		err := checkIKEProposalESNRefused(context.Background(), checkerFixture(fake))
		if err == nil || !strings.Contains(err.Error(), "established an IKE SA") {
			t.Fatalf("err = %v, want rejection when ze-esn-only establishes", err)
		}
	})

	t.Run("rejects unexpected ESP state after refusal", func(t *testing.T) {
		fake := ikeESNScriptedLab()
		fake.answer(zePeer, []string{"ip", xfrmCommand, "state"},
			"src 172.28.0.2 dst 172.28.0.3\n\tproto esp spi 0xdeadbeef reqid 1 mode tunnel\n",
		)
		err := checkIKEProposalESNRefused(context.Background(), checkerFixture(fake))
		if err == nil || !strings.Contains(err.Error(), "installed ESP state") {
			t.Fatalf("err = %v, want rejection when ESP SPI exists after refusal", err)
		}
	})
}
