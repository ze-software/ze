// Design: docs/architecture/fleet-config.md -- what a device lets its hub run
// Related: data_rpc.go -- the key commands, which refuse the managed flag to a hub
// Related: data_rpc_full_restore.go -- acceptFullRestore, which refuses a hub

package cli

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/aaa"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/zefs"
)

// relayIdentity matches the internal relay identity in component/managed.
const relayIdentity = aaa.ReservedInternalPrefix + "fleet-relay"

// managedStatePrefix covers every runtime key the managed client persists
// (hub connection info, local-edit baseline, hash chain, audit outbox).
const managedStatePrefix = "meta/managed/"

// sentByHub reports whether the hub of this device sent the command ctx runs.
func sentByHub(ctx *plugindispatch.CommandContext) bool {
	if ctx == nil {
		return false
	}
	if ctx.Surface == managedhub.RelaySurface {
		return true
	}
	return ctx.Username == relayIdentity
}

// hubLinkKeys are the instance keys outside meta/managed/ that hold whether
// this device follows its hub, its own name, and whether local break-glass
// admin access stays enabled.
var hubLinkKeys = []string{
	zefs.KeyInstanceManaged.Pattern,
	zefs.KeyInstanceName.Pattern,
	zefs.KeyInstanceAdminDisabled.Pattern,
}

// localLoginPrefix holds the login of the local administrator. A start with a part
// of it missing has no local administrator, as if admin-disabled were set.
const localLoginPrefix = "meta/auth/local/"

// localLoginFromHubError refuses a hub that writes or removes a part of the
// local administrator's login, and answers nil for every other key and caller.
// commandPath is the command the operator typed.
func localLoginFromHubError(ctx *plugindispatch.CommandContext, commandPath, key string) *opererr.Error {
	if !strings.HasPrefix(key, localLoginPrefix) {
		return nil
	}
	if !sentByHub(ctx) {
		return nil
	}
	return opererr.New(
		commandPath+": a hub may not change "+key+" on a device",
		"the key is part of the local administrator's login, the way into the device when its hub is away; "+
			"removing it or writing an unreadable value leaves the device with no local administrator. The key is unchanged",
		hubLinkFix(key))
}

func isHubLinkKey(key string) bool {
	if strings.HasPrefix(key, managedStatePrefix) {
		return true
	}
	return slices.Contains(hubLinkKeys, key)
}

// hubLinkFromHubError refuses a hub that writes or removes a hub-link or
// managed-client state key, and answers nil for any other key and any other
// caller. The reason is the one of `request fleet disable`: the hub could not
// undo the change. commandPath is the command the operator typed.
func hubLinkFromHubError(ctx *plugindispatch.CommandContext, commandPath, key string) *opererr.Error {
	if !isHubLinkKey(key) {
		return nil
	}
	if !sentByHub(ctx) {
		return nil
	}
	return opererr.New(
		commandPath+": a hub may not change "+key+" on a device",
		"the key is part of how the device follows its hub or keeps local recovery access. "+
			"A change could end the connection between them, disable local-edit protection, or lock out break-glass access, "+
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
