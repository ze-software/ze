// Design: docs/architecture/iface/management.md -- the sysctl values that a named network instance needs
// Related: instance_sockets.go -- the keys, and the refusal of a value

package iface

import (
	"maps"
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/sysctl"
)

// The tree validator covers a value in the config, and the write guard one set at runtime.
func init() {
	if err := config.RegisterTreeValidator("interface-instance-sockets", refuseOpenInstanceSockets); err != nil {
		panic("BUG: iface: instance socket tree validator registration failed: " + err.Error())
	}
	if _, err := sysctl.RegisterWriteGuard(sourceInstanceSockets, guardInstanceSocket); err != nil {
		panic("BUG: iface: instance socket write guard registration failed: " + err.Error())
	}
}

// refuseOpenInstanceSockets refuses a config that has a named network instance and a
// `sysctl` setting that gives the packets of every instance to the sockets of the default
// one.
func refuseOpenInstanceSockets(tree *config.Tree) error {
	settings := tree.GetContainer("sysctl")
	if settings == nil {
		return nil
	}
	if tree.GetContainer(networkinstance.ConfigRoot) == nil {
		return nil
	}
	instances, err := networkinstance.ParseMap(tree.ToPluginMap())
	// refuse-by-default: guards refuseOpenInstanceSocket -- the network-instance validator refuses a block it cannot read
	if err != nil {
		return nil //nolint:nilerr // the network-instance validator refuses it
	}
	if len(instances.Named()) == 0 {
		return nil
	}
	entries := settings.GetList("setting")
	for _, key := range slices.Sorted(maps.Keys(entries)) {
		value, set := entries[key].Get("value")
		if !set {
			continue
		}
		if err := refuseOpenInstanceSocket(key, value); err != nil {
			return &config.CodedError{Code: diagnostic.CodeConfigPluginVerify, Err: err}
		}
	}
	return nil
}
