// Design: docs/architecture/iface/management.md -- the Linux side of a data-plane interface
// Related: host_side_apply.go -- giveHostSide, which writes these settings with each pair
// Related: config_sysctl.go -- the settings of the units, which go to the sysctl component as events

package iface

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"sync"

	sysctlevents "github.com/ze-software/ze/internal/component/sysctl/events"
	sysctlreg "github.com/ze-software/ze/internal/core/sysctl"
)

// hostSideLeaves are the settings of net.ipv6.conf.<device> that are off on a Linux side that Ze
// made. Linux would otherwise take addresses and a default route from a router advertisement.
var hostSideLeaves = [...]string{"accept_ra", "autoconf"}

const hostSideSettingOff = "0"

// hostSideDevice is a Linux device whose settings Ze wrote.
type hostSideDevice struct {
	name  string
	place HostSidePlace
	// written says that the kernel has both values, and bySysctl that the sysctl component holds
	// a default for them, which Ze has to withdraw.
	written, bySysctl bool
}

// hostSideSettings is the devices that this process wrote settings of, by interface. A pair that
// was there before keeps its settings, so a second commit writes nothing. Safe for concurrent use.
type hostSideSettings struct {
	mu      sync.Mutex
	written map[string]hostSideDevice
}

var hostSettings hostSideSettings

// kernelIPv6Off reports whether the kernel runs with no IPv6 at all (ipv6.disable=1). It then has
// no net.ipv6.conf, and takes nothing from a router advertisement. A var so that the unit tests
// answer for a kernel of either kind.
var kernelIPv6Off = func() bool {
	if _, err := os.Stat("/proc/sys/net"); err != nil {
		return false // Not Linux, or not readable: the write itself then gives the reason.
	}
	_, err := os.Stat("/proc/sys/net/ipv6/conf")
	return errors.Is(err, fs.ErrNotExist)
}

// write turns both settings off on side, the Linux side of iface, and returns when the kernel has
// them. It writes nothing on a pair that somebody else made or that Ze cannot reach, and nothing
// on a kernel with no IPv6, where a pair would otherwise be lost for a setting that has no use.
func (s *hostSideSettings) write(backend HostSideBackend, iface string, side HostSideResult) error {
	if side.Foreign {
		return nil
	}
	if side.Place != HostSideOwnNamespace && side.Place != HostSideNamedNamespace {
		return nil
	}
	if kernelIPv6Off() {
		return nil
	}
	s.mu.Lock()
	earlier, known := s.written[iface]
	s.mu.Unlock()
	same := known && earlier.name == side.HostName && earlier.place == side.Place
	if same && earlier.written && !side.Made {
		return nil
	}
	if known && !same {
		s.forget(iface)
	}

	device := hostSideDevice{name: side.HostName, place: side.Place}
	var err error
	for _, leaf := range hostSideLeaves {
		var bySysctl bool
		bySysctl, err = writeHostSideLeaf(backend, iface, side, leaf)
		device.bySysctl = device.bySysctl || bySysctl
		if err != nil {
			break
		}
	}
	device.written = err == nil
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.written == nil {
		s.written = make(map[string]hostSideDevice)
	}
	s.written[iface] = device
	return err
}

// writeHostSideLeaf writes one setting. The sysctl component writes in Ze's own namespace, where a
// value of the operator wins over this one. The backend writes in another namespace, and also in
// Ze's own when no sysctl component runs.
func writeHostSideLeaf(backend HostSideBackend, iface string, side HostSideResult, leaf string) (bySysctl bool, err error) {
	if side.Place == HostSideOwnNamespace {
		err := sysctlreg.SetDefaultNow("net.ipv6.conf."+side.HostName+"."+leaf, hostSideSettingOff, hostSideSource(side.HostName))
		if !errors.Is(err, sysctlreg.ErrDefaultNowNotRegistered) {
			return true, err
		}
	}
	return false, backend.WriteHostSideSetting(iface, leaf, hostSideSettingOff)
}

// hostSideSource names these defaults to the sysctl component. It is not the source of the leaves
// of the units, whose clear event would take these away too.
func hostSideSource(device string) string { return "interface-host-side:" + device }

// keep forgets every interface that paired does not have.
func (s *hostSideSettings) keep(paired map[string]bool) {
	s.mu.Lock()
	var gone []string
	for iface := range s.written {
		if !paired[iface] {
			gone = append(gone, iface)
		}
	}
	s.mu.Unlock()
	for _, iface := range gone {
		s.forget(iface)
	}
}

// forget withdraws the defaults of the Linux side of iface, unless another interface has a device
// of that name now.
func (s *hostSideSettings) forget(iface string) {
	s.mu.Lock()
	device, known := s.written[iface]
	delete(s.written, iface)
	withdraw := known && device.bySysctl
	for _, other := range s.written {
		if other.name == device.name && other.bySysctl {
			withdraw = false
		}
	}
	s.mu.Unlock()
	if !withdraw {
		return
	}
	eb := GetEventBus()
	if eb == nil {
		return
	}
	payload, _ := json.Marshal(struct { //nolint:errcheck // a struct of one string always encodes
		Source string `json:"source"`
	}{Source: hostSideSource(device.name)})
	if _, err := eb.Emit(sysctlevents.Namespace, sysctlevents.EventClearSourceDefaults, string(payload)); err != nil {
		reportSysctlEmitFailed(loggerPtr.Load(), device.name, "", "", sysctlevents.EventClearSourceDefaults, err)
	}
}
