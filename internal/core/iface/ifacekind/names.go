// Design: docs/architecture/iface/logical-name-resolution.md -- the interface names an entry declares
// Related: ../../networkinstance/validate.go -- configuredInterfaces, a reader of these names
// Related: ../../../component/iface/kind_registry.go -- registerKind, which registers each kind

// Package ifacekind holds what each interface kind says about the names of its
// devices, for the readers of a config that cannot import the interface
// component. It names no kind itself.
package ifacekind

import (
	"errors"
	"fmt"
	"sync"

	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Names says which devices one entry of a list under `interface` declares. The
// zero value is a kind whose entry is one device with the name of its key and
// no LCP host shadow.
type Names struct {
	// PeerLeaf is the leaf whose value names a second device, one with no units.
	PeerLeaf string
	// PortList is the list in the entry whose keys are the devices. Each holds
	// units of its own. The entry itself is then no device.
	PortList string
	// HostSide marks an interface kind that receives a Linux LCP host shadow
	// (TAP or TUN) under VPP when vpp.lcp.enabled is true.
	HostSide bool
}

// Device is one device that an entry declares.
type Device struct {
	Name string
	// Path is the config path of the device inside its entry, and "" for the
	// device that the entry itself is.
	Path string
	// Fields holds the units of the device. It is nil for one that can have none.
	Fields map[string]any
}

// ErrRegistered is returned for a kind that was registered before.
var ErrRegistered = errors.New("interface kind names: the kind is registered already")

var registered struct {
	sync.RWMutex
	names map[string]Names
}

// Register records the names of one kind. A kind MUST call it during init, and
// only when its entry is not simply one device. Safe for concurrent use.
func Register(kind string, names Names) error {
	registered.Lock()
	defer registered.Unlock()
	if _, held := registered.names[kind]; held {
		return fmt.Errorf("%w: %s", ErrRegistered, kind)
	}
	if registered.names == nil {
		registered.names = make(map[string]Names)
	}
	registered.names[kind] = names
	return nil
}

// Of answers the names of kind. A kind that registered nothing has the zero
// value, which is the rule for every such kind. Safe for concurrent use.
func Of(kind string) Names {
	registered.RLock()
	defer registered.RUnlock()
	return registered.names[kind]
}

// Devices answers the devices of the entry called name in the list kind, in a
// fixed order. fields is the entry in Tree.ToPluginMap form.
func Devices(kind, name string, fields map[string]any) []Device {
	names := Of(kind)
	if names.PortList != "" {
		ports := configvalue.ListEntries(fields[names.PortList])
		devices := make([]Device, 0, len(ports))
		for _, port := range ports {
			var path textbuf.Buffer
			path.Str(names.PortList).Byte(' ').Str(configtext.QuoteCommandWord(port.Key))
			devices = append(devices, Device{Name: port.Key, Path: path.String(), Fields: port.Fields})
		}
		return devices
	}
	devices := []Device{{Name: name, Fields: fields}}
	if names.PeerLeaf == "" {
		return devices
	}
	// An entry with no such leaf names no second device.
	if peer, _ := fields[names.PeerLeaf].(string); peer != "" {
		devices = append(devices, Device{Name: peer, Path: names.PeerLeaf})
	}
	return devices
}
