// Design: docs/architecture/fleet-config.md -- what a device lets its hub run
// Related: data_rpc.go -- the key commands, which refuse the managed flag to a hub
// Related: data_rpc_full_restore.go -- acceptFullRestore, which refuses a hub

package cli

import (
	"slices"

	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/zefs"
)

// sentByHub reports whether the hub of this device sent the command ctx runs.
func sentByHub(ctx *plugindispatch.CommandContext) bool {
	if ctx == nil {
		return false
	}
	return ctx.Surface == managedhub.RelaySurface
}

// hubLinkKeys are the keys that hold how this device follows its hub: whether it
// does, its own name, and what it needs to connect. The name also selects the
// configuration the device starts with, so another name can stop its next start.
var hubLinkKeys = []string{
	zefs.KeyInstanceManaged.Pattern,
	zefs.KeyInstanceName.Pattern,
	zefs.KeyManagedHubAddress.Pattern,
	zefs.KeyManagedHubToken.Pattern,
	zefs.KeyManagedHubCA.Pattern,
	zefs.KeyManagedHubTrust.Pattern,
	zefs.KeyManagedFirstStartDNS.Pattern,
}

// hubLinkFromHubError refuses a hub that writes or removes one of hubLinkKeys,
// and answers nil for any other key and any other caller. The reason is the one of
// `request fleet disable`: the hub could not undo the change. commandPath is the
// command the operator typed.
func hubLinkFromHubError(ctx *plugindispatch.CommandContext, commandPath, key string) *opererr.Error {
	if !slices.Contains(hubLinkKeys, key) {
		return nil
	}
	if !sentByHub(ctx) {
		return nil
	}
	return opererr.New(
		commandPath+": a hub may not change "+key+" on a device",
		"the key is part of how the device follows its hub. A change could end the connection between them, "+
			"and the hub could then not put the device back. The key is unchanged",
		hubLinkFix(key))
}

// hubLinkFix answers what to do on the device in place of a refused key command:
// leave the fleet for the managed flag, and the same command for the other keys.
func hubLinkFix(key string) string {
	if key == zefs.KeyInstanceManaged.Pattern {
		return "log in to the device, then run: ze request fleet disable"
	}
	return "log in to the device, then run the same command there"
}

// fullRestoreFromHubError refuses a hub that replaces the whole store, and
// answers nil for any other caller. A store holds the managed flag, the address
// of the hub and the secret for it, so the restored device could leave the fleet.
func fullRestoreFromHubError(ctx *plugindispatch.CommandContext) *opererr.Error {
	if !sentByHub(ctx) {
		return nil
	}
	return opererr.New(
		"a hub may not restore the whole store of a device",
		"the backup also replaces what the device knows about its hub. The device could leave the fleet, "+
			"and the hub could then not put it back. The store is unchanged",
		"log in to the device, then run: ze request data restore path <backup-file> full")
}
