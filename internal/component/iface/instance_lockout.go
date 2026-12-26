// Design: docs/architecture/config/yang-config-design.md -- Management commit lockout guard
// Related: register_commit_lockout.go -- registers the check with the guard
// Related: instance_config.go -- instanceMembers, which answers the kernel device of each member
// Related: instance_lockout_path.go -- sessionPath, the devices the answers to a session need
// Related: dispatch.go -- RouteLookup, which says where the answers to a session leave

package iface

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"reflect"
	"slices"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// ensureLockoutBackend loads the default backend when none is loaded. It is a variable so
// that a test runs where the build has no default.
var ensureLockoutBackend = EnsureBackend

// refuseSessionInterfaceMove refuses a plain commit that newly puts the interface of its
// own session in a named network instance. Moving the interface breaks the live connection
// and changes which routing table carries it, so the operator must use commit confirmed and
// verify reachability in the new instance before keeping the change.
//
// The interfaces of a session are the one that holds the address it is connected to, the
// one its answers leave by, and those of the outer packets when that one is a tunnel. A
// transport that cannot tell the address leaves it out, and a session that arrives on an
// interface which is none of these is not protected.
//
// Everything it cannot find out is a refusal. A config with no member in a named instance,
// and one whose instances and interfaces do not change, asks the backend nothing.
func refuseSessionInterfaceMove(origin sourceaccess.CommitOrigin, previous, candidate map[string]any) error {
	instances, err := networkinstance.ParseMap(candidate)
	if err != nil {
		return unreadCandidate(origin, err)
	}
	hasMember := func(instance networkinstance.Instance) bool { return len(instance.Interfaces) > 0 }
	if !slices.ContainsFunc(instances.Named(), hasMember) {
		return nil
	}
	if sameInstanceConfig(previous, candidate) {
		return nil
	}

	// A running config with no interface block has loaded no backend.
	if err := ensureLockoutBackend(); err != nil {
		return unjudgedMove(origin, err, "it cannot read the interfaces of this router")
	}
	infos, err := ListInterfaces()
	if err != nil {
		return unjudgedMove(origin, err, "it cannot list the interfaces of this router")
	}
	members, err := configuredMembers(candidate, infos)
	if err != nil {
		return unreadCandidate(origin, err)
	}
	moved := newMembers(previous, members, infos)
	if len(moved) == 0 {
		return nil
	}
	for i := range moved {
		device := slices.IndexFunc(infos, func(info InterfaceInfo) bool { return info.Name == moved[i].Device })
		if device >= 0 && deviceHoldsAddress(&infos[device], origin.LocalAddr) {
			return sessionMoveRefusal(origin, &moved[i], "holds "+origin.LocalAddr.String()+", the address your own session is connected to")
		}
	}
	path, err := sessionPath(origin.RemoteAddr, infos)
	for i := range moved {
		if slices.Contains(path, moved[i].Device) {
			return sessionMoveRefusal(origin, &moved[i], "carries your own session")
		}
	}
	if err != nil {
		return unjudgedMove(origin, err, "it does not know which interface carries this session")
	}
	return nil
}

// sameInstanceConfig reports whether two configs have the same instances and interfaces.
func sameInstanceConfig(previous, candidate map[string]any) bool {
	if !reflect.DeepEqual(previous[networkinstance.ConfigRoot], candidate[networkinstance.ConfigRoot]) {
		return false
	}
	return reflect.DeepEqual(previous[configRootInterface], candidate[configRootInterface])
}

// configuredMembers answers the members of the named instances of root, each with the
// device that an apply of root would bind it to. The shared resolver knows the running
// config only, and root can give an interface another device.
func configuredMembers(root map[string]any, infos []InterfaceInfo) ([]instanceMember, error) {
	instances, err := networkinstance.ParseMap(root)
	if err != nil {
		return nil, err
	}
	section, err := json.Marshal(map[string]any{configRootInterface: root[configRootInterface]})
	if err != nil {
		return nil, fmt.Errorf("encode the interface block: %w", err)
	}
	cfg, err := parseIfaceConfig(string(section))
	if err != nil {
		return nil, err
	}
	cfg.Instances = instances
	return cfg.instanceMembers(cfg.bindDevices(infos)), nil
}

// newMembers answers the members whose device previous does not have in the same instance.
// A member that is bound to no device is left out: the listing holds no card for it, so it
// carries no session.
func newMembers(previous map[string]any, members []instanceMember, infos []InterfaceInfo) []instanceMember {
	held := make(map[string]string) // device to instance
	// With a running config that cannot be read every member counts as new, which can only
	// add a refusal.
	if before, err := configuredMembers(previous, infos); err == nil {
		for i := range before {
			held[before[i].Device] = before[i].Instance
		}
	}
	var moved []instanceMember
	for i := range members {
		if members[i].Device == "" {
			continue
		}
		if held[members[i].Device] == members[i].Instance {
			continue
		}
		moved = append(moved, members[i])
	}
	return moved
}

// errNoSessionAddress says that the transport gave no address for the session.
var errNoSessionAddress = errors.New("the address of this session is unknown")

// sessionDevice answers the kernel device by which packets to remote leave this router. A
// link-local address is on every link, so only its zone says which device it is.
func sessionDevice(remote netip.Addr, infos []InterfaceInfo) (string, error) {
	if !remote.IsValid() {
		return "", errNoSessionAddress
	}
	if zone := remote.Zone(); zone != "" {
		for i := range infos {
			if infos[i].Name == zone {
				return zone, nil
			}
		}
		return "", fmt.Errorf("address %s is on interface %s, which this router does not have", remote, zone)
	}
	if remote.Is6() && remote.IsLinkLocalUnicast() {
		return "", fmt.Errorf("link-local address %s names no interface", remote)
	}
	route, err := RouteLookup(networkinstance.Ref{}, remote)
	if err != nil {
		return "", err
	}
	// The backend leaves the name out when it cannot read the device of the route.
	device, _ := route["interface"].(string)
	if device == "" {
		return "", fmt.Errorf("the route to %s names no interface", remote)
	}
	return device, nil
}

// sessionMoveRefusal refuses the move of member. role says what the interface does for the
// session.
func sessionMoveRefusal(origin sourceaccess.CommitOrigin, member *instanceMember, role string) error {
	var problem textbuf.Buffer
	problem.Str("this commit would move interface ").Quoted(member.Name)
	if member.Device != member.Name {
		problem.Str(" (device ").Str(member.Device).Byte(')')
	}
	problem.Str(", which ").Str(role).Str(", to network instance ").Str(member.Instance)
	return opererr.New(problem.String(),
		"moving the interface to another network instance ends this session, so you must verify reachability in the new instance before keeping the change",
		origin.ConfirmFix())
}

// unjudgedMove refuses a commit that gives an interface to a network instance while Ze
// cannot tell whether it is the interface of the session. reason says what Ze cannot do.
func unjudgedMove(origin sourceaccess.CommitOrigin, cause error, reason string) error {
	var why textbuf.Buffer
	why.Str("Ze cannot check that this session could reconnect: ").Str(reason)
	return opererr.Wrap(cause,
		"this commit changes the interfaces of a network instance, and one of them can be the interface of your own session",
		why.String(), origin.ConfirmFix())
}

// unreadCandidate refuses a new config that the check cannot read. Its reader mostly says
// how to correct the config, and that is the fix then: a confirmed commit could not apply
// such a config either.
func unreadCandidate(origin sourceaccess.CommitOrigin, cause error) error {
	if refusal, isRefusal := errors.AsType[*opererr.Error](cause); isRefusal {
		return refusal
	}
	return unjudgedMove(origin, cause, "it cannot read the interfaces and network instances of the new configuration")
}
