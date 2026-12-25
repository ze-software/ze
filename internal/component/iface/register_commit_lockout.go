// Design: docs/architecture/config/yang-config-design.md -- Management commit lockout guard
// Related: instance_lockout.go -- refuseSessionInterfaceMove, the check registered here

package iface

import (
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

func init() {
	slogutil.RegisterSubsystem("iface.verify", "Interface configuration verification and risk checks")
	// Without the check a plain commit could cut the session that makes it, and nothing
	// would say so. A refused registration is a programmer error, so it stops the process.
	if err := sourceaccess.RegisterCommitCheck(sourceaccess.CommitCheck{
		Name:  "interface-network-instance",
		Roots: []string{configRootInterface, networkinstance.ConfigRoot},
		Judge: refuseSessionInterfaceMove,
	}); err != nil {
		panic("BUG: iface: commit lockout check registration refused: " + err.Error())
	}
}
