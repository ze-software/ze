// Design: docs/functional-tests.md -- a restart of the plugin `ike` beside its IPsec rules in VPP.
// Related: vpp_ipsec_takeover_fixture.go -- vppTakeoverRig, and the judge of the log of VPP.
// Related: register_vpp_ipsec_takeover.go -- registers the driver.

package fixture

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// vppIPsecRestartDriver starts ze with IPsec rules in VPP and restarts the plugin `ike` alone. The
// next engine MUST take the rules over in the same VPP process, with the SPD on the WAN interface
// the whole time.
func vppIPsecRestartDriver(ctx context.Context, args []string) error {
	rig, err := newVPPTakeoverRig(ctx, "vpp/vpp-ipsec-restart-keeps-the-rules", args)
	if err != nil {
		return err
	}
	defer rig.end()
	ze, err := rig.startFirst(ctx)
	if err != nil {
		return err
	}
	before, err := plugin16ReadVPPLog(rig.stubLog)
	if err != nil {
		return err
	}
	const restart = "request plugin restart ike"
	code, stdout, stderr, err := runCapturedTimeout(ctx, time.Minute, rig.cliEnv, "ze", "cli", "-c", restart)
	if err != nil {
		return fmt.Errorf("%s: %w", restart, err)
	}
	if code != 0 {
		return fmt.Errorf("%s: exit %d: %s%s", restart, code, stdout, stderr)
	}
	// The rules of before look like those of the next engine, so its own line says that it is there.
	tookOver := Poll(ctx, WaitAttempts(30, vppTakeoverPollDelay, 240), vppTakeoverPollDelay, func() bool {
		return strings.Contains(ze.output.String(), "took over the IPsec rules that an earlier ze left in VPP")
	})
	if !tookOver {
		return fmt.Errorf("the restarted plugin did not take the IPsec rules over (ze=%s)", ze.output.String())
	}
	if err := rig.awaitRules(ctx, ze, "the restarted plugin"); err != nil {
		return err
	}
	if err := rig.sameVPP(); err != nil {
		return err
	}
	entries, err := plugin16ReadVPPLog(rig.stubLog)
	if err != nil {
		return err
	}
	if err := judgeVPPTakeoverLog(entries, len(before)); err != nil {
		return fmt.Errorf("the plugin was restarted here, and no ze was killed: %w", err)
	}
	if err := vppPollDoctorContains(ctx, rig.cliEnv, nil, []string{doctorIPsecSPDConflict, doctorIPsecOldRulesKept}); err != nil {
		return err
	}
	return importSay("the restarted plugin took the IPsec rules over, and VPP holds one SPD")
}
