// Design: docs/architecture/testing/interop.md -- strongSwan 6.1.0 IKE SA proposal ESN refusal checker.
// Related: checkers.go -- scenario registration.
// Related: esn.go -- Child SA ESN scenarios.
package ipsec

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	ikeESNOnlyChild     = "esn-only-child"
	ikeESNFallbackChild = "esn-fallback-child"
	ikeESNRefusalLog    = "proposal carries a transform type this protocol does not use"
)

// checkIKEProposalESNRefused proves that Ze refuses an IKE_SA_INIT proposal carrying
// Transform Type 5 (ESN) with NO_PROPOSAL_CHOSEN while still considering clean sibling
// proposals in the same SA payload (RFC 7296 Sections 3.3.2, 3.3.3, and 3.3.6).
//
// Phase 1 initiates strongSwan `ze-esn-only` (`aes256gcm16-prfsha256-modp2048-esn`),
// requiring strongSwan to receive NO_PROPOSAL_CHOSEN, Ze to log
// `ErrTransformTypeNotUnderstood`, and zero IKE/Child SAs to exist.
// Phase 2 initiates `ze-esn-fallback` (Proposal 1 ESN, Proposal 2 clean) and proves
// establishment and bidirectional ESP traffic across both kernels.
func checkIKEProposalESNRefused(ctx context.Context, lab *scenarioLab) error {
	// Phase 1: sole IKE proposal with Transform Type 5 (ESN) MUST be refused.
	lab.execQuiet(ctx, swanPeer, cmdSwanctl, "--initiate", "--child", ikeESNOnlyChild)
	if err := lab.waitLog(ctx, swanPeer, "NO_PROPOSAL_CHOSEN", lab.timeout); err != nil {
		return fmt.Errorf("strongSwan did not receive NO_PROPOSAL_CHOSEN for ESN-in-IKE proposal: %w", err)
	}
	zeLogs, err := lab.logs(ctx, zePeer)
	if err != nil {
		return err
	}
	if err := requireLogLine(zeLogs, "ze did not log Transform Type 5 (ESN) refusal in IKE_SA_INIT",
		"ike: no acceptable proposal from initiator", "peer="+swanConfigPeer, ikeESNRefusalLog); err != nil {
		return err
	}
	sasBefore, err := lab.listSAs(ctx)
	if err != nil {
		return err
	}
	if strings.Contains(sasBefore, "ESTABLISHED") {
		return interoplab.WithSearchedOutput(errors.New("strongSwan established an IKE SA on ESN-in-IKE proposal"), sasBefore)
	}
	spis, err := lab.espSPIs(ctx, zePeer)
	if err != nil {
		return err
	}
	if len(spis) != 0 {
		return fmt.Errorf("ze installed ESP state %v after refusing ESN-in-IKE proposal", spis)
	}

	// Phase 2: Proposal 1 with ESN followed by clean Proposal 2 MUST fall back to Proposal 2.
	if _, err := lab.exec(ctx, swanPeer, cmdSwanctl, "--initiate", "--child", ikeESNFallbackChild); err != nil {
		return fmt.Errorf("initiate fallback connection %s: %w", ikeESNFallbackChild, err)
	}
	if err := lab.waitChild(ctx, ikeESNFallbackChild); err != nil {
		return fmt.Errorf("strongSwan Child SA %s never installed after fallback: %w", ikeESNFallbackChild, err)
	}
	sasAfter, err := lab.listSAs(ctx)
	if err != nil {
		return err
	}
	if err := requireContains(sasAfter, "ESTABLISHED", "strongSwan IKE SA did not establish on clean fallback proposal"); err != nil {
		return err
	}
	if err := requireContains(sasAfter, "INSTALLED", "strongSwan Child SA did not install on clean fallback proposal"); err != nil {
		return err
	}
	if _, err := lab.waitXFRM(ctx, zePeer); err != nil {
		return err
	}
	if _, err := lab.waitXFRM(ctx, swanPeer); err != nil {
		return err
	}
	return lab.verifyTunnelTraffic(ctx, "no ESP traffic after fallback to clean Proposal 2")
}
