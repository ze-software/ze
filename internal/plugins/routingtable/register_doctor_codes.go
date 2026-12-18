// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/plugins/routingtable
// Related: rule_reconcile.go -- kernel ip rule delete warning sites and runtime doctor findings
// Related: register.go -- Stage 1 runtime DoctorChecks and OnDoctorCheck registration

package routingtable

import (
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// codeRoutingRuleDeleteFailed names a failure removing a Ze-owned kernel
	// fwmark ip rule during reconcile, rollback, or shutdown.
	codeRoutingRuleDeleteFailed = "doctor-routing-rule-delete-failed"

	// routingRuleDeleteCheckName is the runtime doctor check declared at Stage 1
	// and answered by the routing-table plugin's OnDoctorCheck handler.
	routingRuleDeleteCheckName = "routing-rule-delete"
)

func routingRuleDeleteCheckDecl() rpc.DoctorCheckDecl {
	return rpc.DoctorCheckDecl{
		Name:  routingRuleDeleteCheckName,
		Phase: rpc.DoctorPhaseRuntime,
		Codes: []string{codeRoutingRuleDeleteFailed},
	}
}

var routingTableDoctorCodes = []diagnostic.CodeMeta{
	{
		Code:  codeRoutingRuleDeleteFailed,
		Title: "Routing rule could not be deleted from kernel",
		Description: "The routing-table plugin could not delete a stale or rolled-back fwmark ip rule from the Linux " +
			"kernel (missing CAP_NET_ADMIN or netlink error). A stale kernel rule may remain active until the next " +
			"successful reconcile or manual cleanup. Inspect active rules with `ze show routing-rule` and `ip rule show`, " +
			"verify daemon capabilities, and re-apply the configuration.",
		Examples: []string{"ze doctor '|' json", "ze show diagnostic " + codeRoutingRuleDeleteFailed},
	},
}

func init() {
	for _, meta := range routingTableDoctorCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: routing-table: doctor code registration refused: " + err.Error())
		}
	}
}
