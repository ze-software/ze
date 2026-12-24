// Design: docs/features/interfaces.md -- the network instances of a router, read with no running config
// Related: instance_backend.go -- ListInstanceDevices, which this file reads

package iface

import (
	"strings"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// KernelInstances answers the named network instances that the VRF devices of the kernel
// show to the loaded backend. It is for a command that answers in the operator's own process, which has no
// running configuration to read them from. The daemon reads networkinstance.GetRegistry.
// A VRF device without Ze's mark is no instance.
func KernelInstances() (*networkinstance.Registry, error) {
	backend, err := backendOrErr()
	if err != nil {
		return nil, err
	}
	return markedInstances(backend)
}

// markedInstances answers the instances of the VRF devices that Ze marked.
func markedInstances(backend Backend) (*networkinstance.Registry, error) {
	kernel, capable := backend.(InstanceBackend)
	if !capable {
		return nil, opererr.New("this system cannot read the network instances",
			"a network instance is a Linux VRF device, and this interface backend reads none",
			"ze interface routes")
	}
	devices, err := kernel.ListInstanceDevices()
	if err != nil {
		return nil, opererr.Wrap(err, "the network instances of this router could not be read",
			"Ze finds them from the VRF devices of the kernel, and the list of these failed", fixListVRF)
	}
	instances := make([]networkinstance.Instance, 0, len(devices))
	for i := range devices {
		if strings.HasPrefix(devices[i].Alias, vrfnet.OwnedAliasPrefix) {
			instances = append(instances, networkinstance.Instance{Name: devices[i].Name, TableID: devices[i].Table})
		}
	}
	return networkinstance.NewRegistry(instances)
}
