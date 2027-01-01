// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- SPD dispositions: rules that no IPsec of this ze uses
// Related: vpp_leftovers.go -- the check

//go:build ze_vpp

package dataplane

import (
	"errors"

	"go.fd.io/govpp/api"

	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// The check is here and not with those of the engine, which does not run when nobody
// configures IPsec.
func init() {
	if err := diagnostic.RegisterDoctorCheck(diagnostic.DoctorCheck{
		Name:         "ipsec-old-rules",
		Phase:        diagnostic.DoctorPhaseRuntime,
		Order:        759,
		Component:    "ike",
		Dependencies: []string{"vpp"},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{codeDoctorIPsecOldRulesKept},
		Check: func(diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
			return checkOldVPPRules(func() (api.Channel, error) {
				conn := vppcomp.GetActiveConnector()
				if conn == nil {
					return nil, errors.New("this Ze runs no VPP")
				}
				return conn.NewChannel()
			})
		},
	}); err != nil {
		panic("BUG: dataplane: doctor check registration for the old IPsec rules refused: " + err.Error())
	}
}
