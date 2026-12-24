// Design: docs/features/interfaces.md -- kernel routing table of a network instance, offline
// Related: routes.go -- the listing, which this file names an instance for

package cli

import (
	"errors"
	"os"

	ifacepkg "github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
)

// fixListVRF shows the VRF devices, with the mark of Ze as their alias.
const fixListVRF = "ip -details link show type vrf"

// cmdInstanceRoutes lists the routes of one named network instance, for
// `ze interface network instance <name> routes`. Returns exit code.
func cmdInstanceRoutes(name string, args []string) int {
	instance, refusal := kernelInstance(name)
	if refusal != nil {
		os.Stderr.WriteString("error: " + refusal.Error() + "\n") //nolint:errcheck // CLI stderr output
		return 1
	}
	return listRoutes(instance, args)
}

// kernelInstance answers the network instance with this name from the VRF devices of
// the kernel, because this process has no running configuration to read one from.
func kernelInstance(name string) (networkinstance.Ref, *opererr.Error) {
	registry, err := ifacepkg.KernelInstances()
	if err != nil {
		if refusal, worded := errors.AsType[*opererr.Error](err); worded {
			return networkinstance.Ref{}, refusal
		}
		return networkinstance.Ref{}, opererr.Wrap(err, "the network instances of this router could not be read",
			"Ze finds them from the VRF devices of the kernel", fixListVRF)
	}
	instance, err := registry.Ref(name)
	if err != nil {
		// The registry words its refusal for a running daemon, which this process is not.
		return networkinstance.Ref{}, opererr.New("this router has no network instance "+name,
			"no VRF device that Ze made in the kernel has this name", fixListVRF)
	}
	return instance, nil
}

// refuseInstanceSubcommand says that subcmd does not answer in a network instance.
// Returns exit code.
func refuseInstanceSubcommand(name, subcmd string) int {
	refusal := opererr.New("ze interface "+subcmd+" does not answer in network instance "+name,
		"only the routes command tells one network instance from another",
		"ze interface network instance "+name+" "+subcmdRoutes)
	os.Stderr.WriteString("error: " + refusal.Error() + "\n") //nolint:errcheck // CLI stderr output
	return 1
}
