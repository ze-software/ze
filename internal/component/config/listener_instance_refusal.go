// Design: docs/architecture/config/syntax.md -- the network instance a listener entry names
// Overview: listener_instance.go -- which services open their sockets in a named instance
// Related: register_listener_instance.go -- registers refuseListenerInstances on every config door

package config

import (
	"maps"
	"slices"
	"strings"
	"sync"

	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// CodeConfigNetworkInstance is the diagnostic code of a config whose use of a
// network instance is refused. The network-instance plugin registers its
// explanation.
const CodeConfigNetworkInstance = "config-network-instance"

// defaultInstanceOnly is the reason of a service that registered none.
const defaultInstanceOnly = "Ze opens its listeners in the default network instance only"

// listenerInstanceReasons says, by ze:listener service, why the service cannot
// listen in a named network instance. Guarded by listenerInstanceReasonsMu.
var (
	listenerInstanceReasonsMu sync.RWMutex
	listenerInstanceReasons   = map[string]string{}
)

// RegisterListenerDefaultInstanceOnly records why a named ze:listener service
// cannot listen in a named network instance. why is one clause with no final
// period: the refusal of such an entry prints it. A service that registers
// nothing is refused too, with a reason that fits every service.
//
// It is called from the service's own register file. A service that calls
// RegisterListenerInstances is never refused, so it has no reason to register.
func RegisterListenerDefaultInstanceOnly(serviceName, why string) {
	listenerInstanceReasonsMu.Lock()
	listenerInstanceReasons[serviceName] = why
	listenerInstanceReasonsMu.Unlock()
}

// listenerInstanceReason answers why a named service cannot listen in a named
// network instance. Safe for concurrent use.
func listenerInstanceReason(serviceName string) string {
	listenerInstanceReasonsMu.RLock()
	defer listenerInstanceReasonsMu.RUnlock()
	if why, registered := listenerInstanceReasons[serviceName]; registered {
		return why
	}
	return defaultInstanceOnly
}

// ListenerReasonServices answers, sorted, the service names given to
// RegisterListenerDefaultInstanceOnly. A name that DiscoverListenerServices does
// not answer is a reason no refusal prints. Safe for concurrent use.
func ListenerReasonServices() []string {
	listenerInstanceReasonsMu.RLock()
	defer listenerInstanceReasonsMu.RUnlock()
	return slices.Sorted(maps.Keys(listenerInstanceReasons))
}

// ListenerEntryLists answers, sorted, the lists whose entries a start can leave
// out one at a time and that are registered as listeners: a list named `server`,
// or one whose service name ends in "listener". A list that no
// DiscoverListenerServices service has is a block that matches nothing. Safe for
// concurrent use.
func ListenerEntryLists() []string {
	serviceBlocks.RLock()
	defer serviceBlocks.RUnlock()
	var lists []string
	for i := range serviceBlocks.entries {
		block := &serviceBlocks.entries[i]
		list, isEntry := strings.CutSuffix(block.path, serviceBlockWildcardSuffix)
		if !isEntry {
			continue
		}
		if strings.HasSuffix(list, "/server") || strings.HasSuffix(block.service, "listener") {
			lists = append(lists, list)
		}
	}
	slices.Sort(lists)
	return lists
}

// ListenerEntry is one entry of a listener list, as the config writes it.
type ListenerEntry struct {
	// Service is the ze:listener service the entry belongs to.
	Service ListenerService
	// Path is the entry as an operator types it, `environment ssh server mgmt`.
	Path string
	// BlockPath is the entry in the form a startup exclusion names it,
	// `environment/ssh/server[mgmt]`.
	BlockPath string
	// Instance is the network instance the entry names, "default" for an entry
	// that names none. No check that the config declares it was made.
	Instance string
	// Address is the address the entry binds: the written one, or the default of
	// the list. It is not parsed, and it is empty when nothing states one.
	Address string
	// Port is the port the entry binds: the written one, or the default of the
	// list. It is not parsed, and it is empty when nothing states one.
	Port string
	// Enabled is false when the service is disabled, so nothing opens the entry.
	Enabled bool
}

// ListenerEntryPath answers the entry of the ze:listener service called service
// that opens endpoint, as an operator types it: `environment ssh server mgmt`. It
// answers false when no entry of tree does.
func ListenerEntryPath(tree *Tree, schema *Schema, service string, endpoint vrfnet.Endpoint) (string, bool) {
	entries := ListenerEntries(tree, schema)
	for i := range entries {
		entry := &entries[i]
		if entry.Service.Name != service {
			continue
		}
		opens, err := ServerEndpoint{Host: entry.Address, Port: entry.Port, Instance: entry.Instance}.Endpoint()
		// An entry that states no usable listener opens none.
		if err != nil {
			continue
		}
		if opens == endpoint {
			return entry.Path, true
		}
	}
	return "", false
}

// InstanceListeners answers each listener entry of tree that names a network
// instance other than the default one, in the order of ListenerEntries.
func InstanceListeners(tree *Tree, schema *Schema) []ListenerEntry {
	return slices.DeleteFunc(ListenerEntries(tree, schema), func(entry ListenerEntry) bool {
		return entry.Instance == ni.DefaultName
	})
}

// ListenerEntries answers each listener entry of tree, in the order of the
// services and then of the entries.
//
// It reads the entries and not CollectListeners, which leaves out port 0 and
// every service that is disabled: such an entry names its instance all the same.
// It has no contributed endpoint (ContributedListeners), which is no entry.
func ListenerEntries(tree *Tree, schema *Schema) []ListenerEntry {
	var found []ListenerEntry
	for _, svc := range DiscoverListenerServices(schema) {
		if !svc.ServerList {
			continue
		}
		container := tree.GetContainerPath(JoinPath(svc.Containers...))
		if container == nil {
			continue
		}
		enabled := listenerServiceEnabled(svc, container)
		for _, entry := range container.GetListOrdered(svc.ListName) {
			instance, _ := entry.Value.Get(listenerInstanceLeaf) // an entry without the leaf is in the default instance
			if instance == "" {
				instance = ni.DefaultName
			}
			port, _ := entry.Value.Get("port") // an omitted leaf takes the default of the list
			if port == "" {
				port = svc.DefaultPort
			}
			found = append(found, ListenerEntry{
				Service:   svc,
				Path:      listenerEntryPath(svc, container.ListEntryKey(svc.ListName, entry.Key)),
				BlockPath: listenerListPath(svc) + "[" + entry.Key + "]",
				Instance:  instance,
				Address:   listenerEntryAddress(svc, entry.Value),
				Port:      port,
				Enabled:   enabled,
			})
		}
	}
	return found
}

// listenerListPath answers the config path of svc's listener list, such as
// `environment/ssh/server`.
func listenerListPath(svc ListenerService) string {
	return AppendPath(JoinPath(svc.Containers...), svc.ListName)
}

// refuseListenerInstances refuses each listener entry in a named network
// instance whose service opens its sockets in the default one only. Without the
// refusal the socket would open in the default instance, where nobody asked for
// it. A start leaves out these entries and no other.
//
// A name the config does not declare is left to the network-instance plugin,
// which refuses the whole text for it and lists the names there are. That
// plugin brings the `network` block, so in a build without the block no name can
// be declared and every named instance is refused here.
func refuseListenerInstances(tree *Tree) []TreeFailure {
	schema, err := YANGSchema()
	if err != nil {
		return []TreeFailure{{Err: opererr.Wrap(err, "the network instances of the listeners could not be checked",
			"the compiled config schema is unavailable, so a service could listen in another network instance than the one written",
			"ze doctor")}}
	}
	entries := InstanceListeners(tree, schema)
	if len(entries) == 0 {
		return nil
	}
	_, err = schema.Lookup(ni.ConfigRoot)
	namesJudged := err == nil
	var failures []TreeFailure
	for i := range entries {
		entry := &entries[i]
		if entry.Service.OpensInInstances {
			continue
		}
		if namesJudged {
			if !declaresInstance(tree, entry.Instance) {
				continue
			}
		}
		var problem, fix textbuf.Buffer
		problem.Str(entry.Path).Str(": this service cannot listen in network instance ").Str(entry.Instance)
		fix.Str("delete ").Str(entry.Path).Byte(' ').Str(listenerInstanceLeaf)
		failures = append(failures, TreeFailure{
			BlockPath: entry.BlockPath,
			Err: &CodedError{
				Code: CodeConfigNetworkInstance,
				Err:  opererr.New(problem.String(), listenerInstanceReason(entry.Service.Name), fix.String()),
			},
		})
	}
	return failures
}

// declaresInstance reports whether tree holds `network { instance <name> }`.
func declaresInstance(tree *Tree, name string) bool {
	network := tree.GetContainer(ni.ConfigRoot)
	if network == nil {
		return false
	}
	return network.getListEntry(ni.InstanceListKey, name) != nil
}
