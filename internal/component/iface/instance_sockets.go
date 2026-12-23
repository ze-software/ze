// Design: docs/architecture/iface/management.md -- a socket of the default instance and the packets of the others
// Related: instance_place.go -- holds the values before the first VRF device
// Related: config_sysctl.go -- the other sysctl defaults of this component

package iface

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"sync/atomic"

	sysctlevents "github.com/ze-software/ze/internal/component/sysctl/events"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// instanceSocketKeys are the kernel settings that decide whether a socket bound to no
// device receives the packets of every VRF. With 0 it gets those of the default network
// instance only. Each covers IPv4 and IPv6.
var instanceSocketKeys = []string{
	"net.ipv4.raw_l3mdev_accept",
	"net.ipv4.tcp_l3mdev_accept",
	"net.ipv4.udp_l3mdev_accept",
}

const (
	// instanceSocketClosed is the value Ze holds the keys at while an instance exists.
	instanceSocketClosed = "0"
	// sourceInstanceSockets is the first part of the source of these sysctl defaults, and
	// the key is the rest: the sysctl plugin withdraws every default of a source at once. It
	// is apart from componentNameInterface so that clearing it touches no default of a device.
	sourceInstanceSockets = "interface-network-instance"
	// instanceSocketWhy is why Ze refuses any other value.
	instanceSocketWhy = "a socket of the default network instance would receive the packets of every other instance"
)

var errNoSysctlBus = errors.New("iface: the event bus is not there yet, so no sysctl can be set")

// instanceSocketsHeld is true from the moment Ze asks for the values until it withdraws
// them, so the write guard refuses for as long as an instance depends on them.
var instanceSocketsHeld atomic.Bool

// readInstanceSocket reads one of instanceSocketKeys from the kernel. A test replaces it.
// The sysctl component has such a read, and imports the plugin server, which imports this
// package. None of the keys names a device, so each dot is one directory.
var readInstanceSocket = func(key string) (string, error) {
	value, err := os.ReadFile("/proc/sys/" + strings.ReplaceAll(key, ".", "/"))
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(value)), nil
}

// holdInstanceSockets asks for the three values and reads each one back. The sysctl plugin
// writes them while the event is delivered, and only logs a write that fails, so the read
// is what tells. The error of a value that does not hold is one for the operator.
//
// When it fails the values stay asked for. The caller MUST then call
// releaseInstanceSockets, unless they were held before.
func holdInstanceSockets() error {
	if GetEventBus() == nil {
		return errNoSysctlBus
	}
	if instanceSocketsHeld.Swap(true) {
		if err := repairInstanceSockets(); err != nil {
			return err
		}
		return checkInstanceSockets()
	}
	for _, key := range instanceSocketKeys {
		if err := askInstanceSocket(key); err != nil {
			return err
		}
	}
	return checkInstanceSockets()
}

// repairInstanceSockets asks again for each value that another program changed, and leaves
// the others alone. The sysctl plugin does not write a default that it holds already, so
// the default is withdrawn first.
func repairInstanceSockets() error {
	for _, key := range instanceSocketKeys {
		value, err := readInstanceSocket(key)
		if err != nil {
			return refuseUnreadSocket(key, err)
		}
		if value == instanceSocketClosed {
			continue
		}
		if err := withdrawInstanceSocket(key); err != nil {
			return err
		}
		if err := askInstanceSocket(key); err != nil {
			// The caller goes on with the instances it had, and they need the value.
			return errors.Join(err, askInstanceSocket(key))
		}
	}
	return nil
}

// releaseInstanceSockets withdraws the values, so each key goes back to another claim on
// it, or to the value it had before Ze. It does nothing when Ze did not ask for them. When
// it fails, each value is asked for as before.
func releaseInstanceSockets() error {
	if !instanceSocketsHeld.Load() {
		return nil
	}
	for i, key := range instanceSocketKeys {
		err := withdrawInstanceSocket(key)
		if err == nil {
			continue
		}
		errs := []error{err}
		for _, withdrawn := range instanceSocketKeys[:i] {
			errs = append(errs, askInstanceSocket(withdrawn))
		}
		return errors.Join(errs...)
	}
	instanceSocketsHeld.Store(false)
	return nil
}

func instanceSocketSource(key string) string { return sourceInstanceSockets + ":" + key }

func askInstanceSocket(key string) error {
	return emitInstanceSocket(sysctlevents.EventDefault, map[string]string{
		"key": key, "value": instanceSocketClosed, "source": instanceSocketSource(key),
	})
}

func withdrawInstanceSocket(key string) error {
	return emitInstanceSocket(sysctlevents.EventClearSourceDefaults, map[string]string{"source": instanceSocketSource(key)})
}

func emitInstanceSocket(event string, fields map[string]string) error {
	eb := GetEventBus()
	if eb == nil {
		return errNoSysctlBus
	}
	payload, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	_, err = eb.Emit(sysctlevents.Namespace, event, string(payload))
	return err
}

// checkInstanceSockets refuses the first key the kernel does not hold at 0.
func checkInstanceSockets() error {
	for _, key := range instanceSocketKeys {
		value, err := readInstanceSocket(key)
		if err != nil {
			return refuseUnreadSocket(key, err)
		}
		if value != instanceSocketClosed {
			var problem textbuf.Buffer
			problem.Str("a named network instance needs ").Str(key).Str(" at 0, and the kernel holds ").Str(value)
			return opererr.New(problem.String(), instanceSocketWhy, closeInstanceSocketFix(key))
		}
	}
	return nil
}

// refuseUnreadSocket answers for a key the kernel does not have, or does not let Ze read.
// The first is a kernel with no L3 master devices, so with no VRF device either.
func refuseUnreadSocket(key string, err error) error {
	var problem, fix textbuf.Buffer
	problem.Str("a named network instance needs ").Str(key).Str(" at 0, and Ze cannot read it")
	fix.Str("ls -l /proc/sys/").Str(strings.ReplaceAll(key, ".", "/")).Str("; zgrep NET_L3_MASTER_DEV /proc/config.gz")
	return opererr.Wrap(err, problem.String(), instanceSocketWhy, fix.String())
}

// guardInstanceSocket refuses a runtime write that opens one of the keys while an instance
// exists. It has the form of a sysctl.WriteGuard.
func guardInstanceSocket(key, value string) error {
	if !instanceSocketsHeld.Load() {
		return nil
	}
	return refuseOpenInstanceSocket(key, value)
}

// refuseOpenInstanceSocket refuses a value other than 0 for one of the keys, and passes
// every other key. The caller has established that a named instance exists.
func refuseOpenInstanceSocket(key, value string) error {
	key = strings.ReplaceAll(key, "/", ".")
	if !slices.Contains(instanceSocketKeys, key) {
		return nil
	}
	if strings.TrimSpace(value) == instanceSocketClosed {
		return nil
	}
	var problem textbuf.Buffer
	problem.Str("sysctl ").Str(key).Str(" cannot be ").Str(value).Str(" while a named network instance exists")
	return opererr.New(problem.String(), instanceSocketWhy, closeInstanceSocketFix(key))
}

// closeInstanceSocketFix is the config line that holds key at 0. A configured value comes
// before one set at runtime and before the default of any component.
func closeInstanceSocketFix(key string) string {
	var fix textbuf.Buffer
	return fix.Str("set sysctl setting ").Str(key).Str(" value 0").String()
}
