// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- SPD dispositions: rules that no IPsec of this ze uses
// Related: vpp_takeover.go -- the takeover, when this ze runs IPsec on VPP
// Related: vpp.go -- newVPPBackend and Close, which set vppBackendLoaded
// Related: register_vpp_leftovers.go -- the registration of the check

//go:build ze_vpp

package dataplane

import (
	"sync/atomic"
	"time"

	"go.fd.io/govpp/api"

	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// vppBackendLoaded says that this ze runs IPsec on VPP, from the load of the backend to the
// end of its Close. It is no question to the registry, whose lock a Close can hold for long.
var vppBackendLoaded atomic.Bool

// oldRulesAnswerMax is how long the doctor waits for VPP.
const oldRulesAnswerMax = 2 * time.Second

// checkOldVPPRules reports that VPP holds Ze's SPD while no IPsec of this ze uses it. VPP
// judges packets by it until somebody takes it over or VPP ends. Ze does not remove it: it
// cannot be certain that the operator wants no tunnel any more, and without the rules the
// traffic of a wanted tunnel leaves in the clear.
//
// A VPP that cannot be asked, or that does not answer in time, gives no finding here. The
// checks of the VPP component report such a VPP.
func checkOldVPPRules(open func() (api.Channel, error)) []diagnostic.Diagnostic {
	if vppBackendLoaded.Load() {
		return nil
	}
	ch, err := open()
	// refuse-by-default: guards init -- without a connection nobody knows of a rule, and the VPP component reports that VPP
	if err != nil {
		return nil
	}
	defer ch.Close()
	ch.SetReplyTimeout(min(oldRulesAnswerMax, vppcomp.ReplyTimeout()))
	spds, err := (&vppBackend{ch: ch}).spdIDs()
	// refuse-by-default: guards init -- a silent VPP is a finding of the VPP component, not one about rules
	if err != nil {
		return nil
	}
	if !spds[VPPSPDID] {
		return nil
	}
	// A backend that was loaded meanwhile can have made that SPD.
	if vppBackendLoaded.Load() {
		return nil
	}
	return []diagnostic.Diagnostic{{
		Code:     codeDoctorIPsecOldRulesKept,
		Severity: diagnostic.SeverityWarning,
		Message: "VPP still holds the IPsec rules of an earlier Ze, and no IPsec of this Ze uses them. They judge every packet on the interface that they were made for: " +
			"the traffic of the old tunnels does not leave in the clear, and other traffic there can be dropped. " +
			"Ze does not remove them by itself, because it cannot be certain that you want no tunnel any more. " +
			"If you want the tunnels on VPP, do not restart Ze or VPP: that ends the rules, and the traffic of the tunnels can leave in the clear. Correct `vpn ipsec`, and Ze takes the rules over. " +
			"If you want no IPsec on VPP, restart VPP. That removes the rules, and ends the traffic through VPP until it is back.",
		Fix: "correct `vpn ipsec` and commit, or edit the file and run `ze signal reload`\n" +
			"or, only if you want no IPsec on VPP, restart VPP:\n" + vppcomp.RestartCommand(),
	}}
}
