// Design: docs/architecture/cli/command-namespacing.md -- a listener entry is judged in the instance it names
// Related: validate.go -- the unscoped check, which judges the endpoints that have no entry
// Related: register.go -- registers refuseListenerAddresses on every config door

package networkinstance

import (
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/configtext"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// listenerAddressCheck names refuseListenerAddresses among the config checks.
const listenerAddressCheck = "network-instance-listener-address"

// instanceLeaf is the leaf of a listener entry that names its instance, with the
// space that separates it from the path of the entry.
const instanceLeaf = " network-instance"

// refuseListenerAddresses judges the address of each listener entry in the
// network instance that the entry names. An address that only another instance
// holds is refused, and so are a loopback address in a named instance and any
// named instance on VPP. An address that no interface of the config holds is
// accepted: a DHCP lease or an interface Ze does not manage can bring it.
//
// Each refusal is of one entry, so a start leaves out that entry alone. An entry
// gets one refusal at a time: one that names an unknown instance
// (refuseUnknownListenerInstance), or whose service cannot listen in the
// instance (config.RegisterListenerInstances), has its refusal already.
//
// An entry of the default instance is judged while its service is enabled. One of
// a named instance is judged always, as its name is.
func refuseListenerAddresses(tree *config.Tree) []config.TreeFailure {
	if tree.GetContainer(ni.ConfigRoot) == nil {
		return nil
	}
	root := tree.ToPluginMap()
	instances, err := ni.ParseMap(root)
	// refuse-by-default: guards validateNetworkInstanceTree -- it makes the same call and refuses the whole config with this error
	if err != nil {
		return nil
	}
	if len(instances.Named()) == 0 {
		return nil
	}
	kinds, err := interfaceKinds()
	// refuse-by-default: guards validateNetworkInstanceTree -- it makes the same call and refuses the whole config with this error
	if err != nil {
		return nil
	}
	schema, err := config.YANGSchema()
	if err != nil {
		return []config.TreeFailure{{Err: listenAddressesUnread(err)}}
	}
	judge := listenerJudge{
		tree:      tree,
		instances: instances,
		root:      root,
		kinds:     kinds,
		vpp:       config.PrimaryDataPlaneIs(tree, "vpp"),
		addresses: make(map[string]*ni.InstanceAddresses),
	}
	entries := config.ListenerEntries(tree, schema)
	var failures []config.TreeFailure
	for i := range entries {
		if refusal := judge.refuse(&entries[i]); refusal != nil {
			failures = append(failures, config.TreeFailure{BlockPath: entries[i].BlockPath, Err: refusedInstance(refusal)})
		}
	}
	return failures
}

// listenAddressesUnread refuses a config whose listeners cannot be read, because
// the compiled schema is unavailable.
func listenAddressesUnread(err error) error {
	return opererr.Wrap(err, "the listen addresses could not be compared with the network instances",
		"the compiled config schema is unavailable, so a service could listen where nobody reaches it",
		"ze doctor")
}

// listenerJudge judges the listener entries of one config.
type listenerJudge struct {
	tree      *config.Tree
	instances *ni.Registry
	root      map[string]any
	kinds     []string
	// vpp is true when the interfaces are on VPP.
	vpp bool
	// addresses holds the addresses of each instance an entry has named so far.
	addresses map[string]*ni.InstanceAddresses
}

// refuse answers the first refusal of entry, and nil when it is accepted or when
// another check refuses it.
func (j *listenerJudge) refuse(entry *config.ListenerEntry) error {
	address, _ := netip.ParseAddr(entry.Address) // the type of the leaf refuses one that does not parse, and it is not valid below
	address = address.Unmap()
	if entry.Instance == ni.DefaultName {
		if !entry.Enabled {
			return nil
		}
	} else {
		declared := slices.ContainsFunc(j.instances.Named(), func(named ni.Instance) bool { return named.Name == entry.Instance })
		if !declared {
			return nil // refuseUnknownListenerInstance refuses it
		}
		if !entry.Service.OpensInInstances {
			return nil // the config component refuses it
		}
		if j.vpp {
			return listenerOnVPP(entry)
		}
		if j.tree != nil {
			serviceTree := j.tree.GetContainerPath(config.JoinPath(entry.Service.Containers...))
			if clamped, reason, fix := config.ListenerLoopbackClamped(entry.Service.Name, serviceTree); clamped {
				return listenerClampedToLoopback(entry, reason, fix)
			}
		}
		if address.IsLoopback() {
			return listenerOnLoopback(entry, address)
		}
	}
	if !address.IsValid() {
		return nil
	}
	if address.IsUnspecified() {
		return nil
	}
	held := j.addressesOf(entry.Instance)
	if len(held.Holders(address)) > 0 {
		return nil
	}
	elsewhere := held.Elsewhere(address)
	if len(elsewhere) == 0 {
		return nil
	}
	return listenerAddressElsewhere(entry, address, elsewhere[0])
}

// addressesOf answers the addresses of instance, read once for each config.
func (j *listenerJudge) addressesOf(instance string) *ni.InstanceAddresses {
	held, read := j.addresses[instance]
	if !read {
		held = ni.AddressesOf(instance, j.instances, j.root, j.kinds)
		j.addresses[instance] = held
	}
	return held
}

// listenerOnVPP refuses an entry in a named instance on VPP.
func listenerOnVPP(entry *config.ListenerEntry) error {
	var problem, fix textbuf.Buffer
	problem.Str(entry.Path).Str(": a listener cannot be in network instance ").Str(entry.Instance).
		Str(" with interface backend vpp")
	fix.Str("delete ").Str(entry.Path).Str(instanceLeaf)
	return opererr.New(problem.String(),
		"on VPP a network instance has no Linux VRF device, so nothing can open the listener there", fix.String())
}

// listenerOnLoopback refuses a loopback address in a named instance. Linux
// refuses the bind: the loopback addresses are not in the table of a VRF.
func listenerOnLoopback(entry *config.ListenerEntry, address netip.Addr) error {
	wildcard := netip.IPv4Unspecified()
	if address.Is6() {
		wildcard = netip.IPv6Unspecified()
	}
	var problem, fix textbuf.Buffer
	problem.Str(entry.Path).Str(" ip: ").Str(address.String()).
		Str(" is a loopback address, and network instance ").Str(entry.Instance).Str(" has none")
	fix.Str("set ").Str(entry.Path).Str(" ip ").Str(wildcard.String()).
		Str(", or delete ").Str(entry.Path).Str(instanceLeaf)
	return opererr.New(problem.String(),
		`the loopback addresses are in the default network instance only, so Linux refuses this listener with "cannot assign requested address"`,
		fix.String())
}

// listenerClampedToLoopback refuses an entry in a named instance when its
// service configuration forces every listener to bind on 127.0.0.1 regardless of
// the written ip leaf (AC-13: MCP without bind-remote true, web with insecure
// true).
func listenerClampedToLoopback(entry *config.ListenerEntry, reason, clampFix string) error {
	var problem, fix textbuf.Buffer
	problem.Str(entry.Path).Str(": ").Str(reason).
		Str(", and network instance ").Str(entry.Instance).Str(" has no loopback address")
	fix.Str(clampFix).Str(", or delete ").Str(entry.Path).Str(instanceLeaf)
	return opererr.New(problem.String(),
		`the loopback addresses are in the default network instance only, so Linux refuses this listener with "cannot assign requested address"`,
		fix.String())
}

// listenerAddressElsewhere refuses an address that only at, an interface of
// another instance than the one of entry, holds.
func listenerAddressElsewhere(entry *config.ListenerEntry, address netip.Addr, at ni.InstanceInterface) error {
	var problem, why, fix textbuf.Buffer
	problem.Str(entry.Path).Str(" ip: address ").Str(address.String()).Str(" is only on interface ").
		Quoted(at.Interface).Str(", which belongs to network instance ").Str(at.Instance)
	if !entry.Service.OpensInInstances { // the entry is in the default instance, and cannot leave it
		fix.Str("delete ").Str(ni.ConfigRoot).Byte(' ').Str(ni.InstanceListKey).Byte(' ').
			Str(configtext.QuoteCommandWord(at.Instance)).Byte(' ').Str(ni.InterfaceLeaf).Byte(' ').
			Str(configtext.QuoteCommandWord(at.Interface))
		return opererr.New(problem.String(), "a listen address works in the default network instance only", fix.String())
	}
	why.Str("a listener in network instance ").Str(entry.Instance).Str(" answers only on the addresses of that instance")
	if at.Instance == ni.DefaultName {
		fix.Str("delete ").Str(entry.Path).Str(instanceLeaf)
	} else {
		fix.Str("set ").Str(entry.Path).Str(instanceLeaf).Byte(' ').Str(configtext.QuoteCommandWord(at.Instance))
	}
	return opererr.New(problem.String(), why.String(), fix.String())
}
