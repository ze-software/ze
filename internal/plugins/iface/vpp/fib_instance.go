// Design: docs/features/interfaces.md -- the VPP backend reads the default network instance only
// Overview: fib.go -- the FIB reads that ask here first

package ifacevpp

import (
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// refuseNamedInstance refuses a read of the VPP FIB for a named network instance, and
// answers nil for the default one. what names the thing the caller asked for. An empty
// answer would say that the instance has no route.
func refuseNamedInstance(instance networkinstance.Ref, what string) error {
	if instance.IsDefault() {
		return nil
	}
	var problem textbuf.Buffer
	problem.Str("the VPP backend cannot read ").Str(what).Str(" of network instance ").Quoted(instance.Name())
	return opererr.New(problem.String(),
		"it reads the default FIB table of VPP, which holds no route of a named instance",
		"set interface backend kernel")
}
