// Design: docs/architecture/cli/command-namespacing.md -- `network { instance <name> { ... } }`
// Related: register.go -- registers validateNetworkInstanceTree on every config door
// Related: reference.go -- the names a leaf that references an instance may hold
// Related: listener_address.go -- the address of a listener entry, judged in its instance

package networkinstance

import (
	"errors"
	"fmt"
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// interfaceSection is the config container whose lists are interface kinds.
const interfaceSection = "interface"

// codeConfigNetworkInstance is the diagnostic code of a refused `network`
// block, and of a listener entry refused for the instance it names. register.go
// registers its explanation.
const codeConfigNetworkInstance = config.CodeConfigNetworkInstance

// codeConfigOtherSystem is the code of a correct instance on a system that is
// not Linux. The verdict is about this host and not about the config, so it has
// a host-verdict code: a sweep of configs on a Mac does not call the file wrong.
const codeConfigOtherSystem = diagnostic.CodeConfigHostBackend

// validateNetworkInstanceTree judges the network instances of one config. It
// runs on every config load, so a config that declares no instance passes.
//
// It refuses a wrong instance for what is wrong with it, and a feature of the
// default instance that uses an interface of a named one. Those refusals carry
// codeConfigNetworkInstance. It refuses a correct instance only on a system that
// is not Linux, with codeConfigOtherSystem. When the interface schema cannot be
// read, the error carries no code, so it is reported as a validator that is
// unavailable.
//
// Two checks are not here. The kernel gate (the iface-vrf capability of
// internal/plugins/iface/netlink, asked by internal/component/kernelcap)
// refuses an instance on a kernel without VRF devices when the kernel data plane
// is in use, and the data-plane check (dataplane.go) refuses one on a data plane
// other than kernel and vpp.
//
// The name a listener entry gives is judged here too, with no `network` block as
// well. The reference walk refuses the same name, but a start takes a failure of
// that walk for one of the service and leaves the service out: this check has no
// block, so the start refuses the text.
func validateNetworkInstanceTree(tree *config.Tree) error {
	if err := refuseUnknownListenerInstance(tree); err != nil {
		return err
	}
	if tree.GetContainer(ni.ConfigRoot) == nil {
		return nil
	}
	root := tree.ToPluginMap()
	instances, err := ni.ParseMap(root)
	if err != nil {
		return refusedInstance(err)
	}
	named := instances.Named()
	if len(named) == 0 {
		return nil
	}
	kinds, err := interfaceKinds()
	if err != nil {
		return opererr.Wrap(err, "the names of the network instances could not be checked",
			"the compiled interface schema is unavailable, so a name that is also an interface would pass",
			"ze doctor")
	}
	if err := ni.ValidateInterfaceCollisions(instances, root, kinds); err != nil {
		return refusedInstance(err)
	}
	listeners, err := listenAddressUse(tree)
	if err != nil {
		return listenAddressesUnread(err)
	}
	// A feature of the default instance cannot use an interface of a named one.
	if err := ni.ValidateInterfaceUses(instances, root, kinds, listeners); err != nil {
		return refusedInstance(err)
	}
	if err := systemRefusal(config.SchemaOS(), named[0].Name); err != nil {
		return &config.CodedError{Code: codeConfigOtherSystem, Err: err}
	}
	return nil
}

// refuseUnknownListenerInstance refuses the first listener entry that names an
// instance the config does not declare, with the entry, the name and the names
// there are.
func refuseUnknownListenerInstance(tree *config.Tree) error {
	schema, err := config.YANGSchema()
	if err != nil {
		return opererr.Wrap(err, "the network instances that the listeners name could not be checked",
			"the compiled config schema is unavailable, so a listener could name an instance that does not exist",
			"ze doctor")
	}
	entries := config.InstanceListeners(tree, schema)
	if len(entries) == 0 {
		return nil
	}
	declared := networkInstanceReference(tree.ToPluginMap(), nil)
	for i := range entries {
		entry := &entries[i]
		unknown := declared.Check(entry.Instance)
		if unknown == nil {
			continue
		}
		refusal, ok := errors.AsType[*opererr.Error](unknown)
		if !ok {
			return refusedInstance(fmt.Errorf("%s: %w", entry.Path, unknown))
		}
		var problem textbuf.Buffer
		problem.Str(entry.Path).Str(": ").Str(refusal.Problem())
		return refusedInstance(opererr.New(problem.String(), refusal.Why(), refusal.Fix()))
	}
	return nil
}

// refusedInstance puts codeConfigNetworkInstance on a refusal. Its text stays
// the refusal's own.
func refusedInstance(refusal error) error {
	return &config.CodedError{Code: codeConfigNetworkInstance, Err: refusal}
}

// systemRefusal refuses the named instance name on a system other than Linux,
// and answers nil on Linux. system is a runtime.GOOS value. The config check and
// `show network instance` both answer it. ValidateName accepted name, so it
// needs no quotes in the fix.
func systemRefusal(system, name string) error {
	if system == "linux" {
		return nil
	}
	var problem, why, fix textbuf.Buffer
	problem.Str("network instance ").Str(name).Str(": network instances need Linux")
	why.Str("this host runs on ").Str(system).
		Str(", and Ze makes an instance with a Linux VRF device, so only a Linux router can run this config")
	fix.Str("run ze config validate on the Linux router this config is for, or delete ").
		Str(ni.ConfigRoot).Byte(' ').Str(ni.InstanceListKey).Byte(' ').Str(name)
	return opererr.New(problem.String(), why.String(), fix.String())
}

// listenAddressUse answers the use of the listen addresses that no listener entry
// of tree writes: those a contributor adds, such as the published port of a
// container. No block of the config is theirs alone, so one refuses the whole
// text. refuseListenerAddresses judges the entries.
//
// An endpoint in a named instance is no use of the default one, so it is left
// out: its address belongs to its own instance.
func listenAddressUse(tree *config.Tree) (ni.InterfaceUse, error) {
	schema, err := config.YANGSchema()
	if err != nil {
		return ni.InterfaceUse{}, err
	}
	endpoints := config.ContributedListeners(tree, schema)
	return ni.InterfaceUse{
		Feature: "a listen address",
		Kind:    ni.InterfaceUseLocalAddress,
		Values: func(map[string]any) []ni.InterfaceUseValue {
			values := make([]ni.InterfaceUseValue, 0, len(endpoints))
			for i := range endpoints {
				endpoint := &endpoints[i]
				if endpoint.Device() != "" {
					continue
				}
				address := endpoint.IP.String()
				if endpoint.Zone != "" {
					address += "%" + endpoint.Zone
				}
				path := endpoint.Path
				if path == "" { // a contributed endpoint, such as a container port, has the name of its service alone
					path = endpoint.Service
				}
				values = append(values, ni.InterfaceUseValue{Value: address, Path: path})
			}
			return values
		},
	}, nil
}

// interfaceKinds answers the lists under `interface` in the compiled schema,
// sorted: each one is a kind of interface. The `configured-interface`
// reference source (internal/component/iface) derives its kinds the same way,
// and TestInterfaceKindsMatchConfiguredInterfaceSource compares the two.
//
// It reads the schema on each call, so a kind another module adds is found.
func interfaceKinds() ([]string, error) {
	schema, err := config.YANGSchema()
	if err != nil {
		return nil, err
	}
	node, err := schema.Lookup(interfaceSection)
	if err != nil {
		return nil, err
	}
	container, ok := node.(*config.ContainerNode)
	if !ok {
		return nil, fmt.Errorf("interface schema node is %T, want a container", node)
	}
	var kinds []string
	for _, child := range container.Children() {
		if container.Get(child).Kind() == config.NodeList {
			kinds = append(kinds, child)
		}
	}
	slices.Sort(kinds)
	return kinds, nil
}
