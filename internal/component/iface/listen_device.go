// Design: docs/architecture/iface/logical-name-resolution.md -- the device a server binds for a listen-interface
// Related: dispatch.go -- ResolveDevice, whose refusal ListenDevice explains to the operator
// Related: resolve_testhook.go -- the selector maps a consumer package's test publishes
// Related: validate.go -- maxIfaceNameLen and ifaceNameLengthError, the device name length

package iface

import (
	"errors"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// ListenDevice answers the kernel device that service, a block of `service`
// such as "tftp-server", listens on for its listen-interface name.
//
// Every refusal is a *opererr.Error, and the caller MUST NOT bind the name in
// its place: a kernel device that only wears the name is not the one the
// operator chose. It refuses a name whose os-name or mac match selector answers
// no single present device, a selector it could not look up, and a device name
// longer than Linux allows (LongListenDevice). A name with no selector is its
// own kernel device, which also serves `ze provision`, where no iface backend
// is loaded.
func ListenDevice(service, name string) (string, error) {
	device, err := ResolveDevice(name)
	if long := LongListenDevice(device, err); long != nil {
		return "", listenLengthError(service, name, long)
	}
	if err != nil {
		if SelectorNamesNoSingleDevice(err) {
			return "", listenSelectorError(service, name, err)
		}
		return "", listenLookupError(service, name, err)
	}
	// An empty device would leave a device-bound socket open on every interface.
	if device == "" {
		return "", listenSelectorError(service, name, errIfaceSelectorUnresolved)
	}
	return device, nil
}

// LongListenDevice answers why a socket cannot be bound to a device whose name
// is longer than Linux allows, or nil when the length is no obstacle. device
// and resolveErr are the two answers of ResolveDevice: a backend that refuses
// the length itself leaves the name in the error.
//
// The kernel cuts an SO_BINDTODEVICE name to maxIfaceNameLen bytes and reports
// no error, so enp129s0f0np0.1000 binds enp129s0f0np0.1, another VLAN. Every
// caller that binds the answer of ResolveDevice for a server without a login
// MUST ask here first; ListenDevice does.
func LongListenDevice(device string, resolveErr error) error {
	if refused, ok := errors.AsType[*ifaceNameLengthError](resolveErr); ok {
		device = refused.name
	}
	if len(device) <= maxIfaceNameLen {
		return nil
	}
	var tb textbuf.Buffer
	return errors.New(tb.Str("the kernel device name ").Quoted(device).Str(" has ").Int(int64(len(device))).
		Str(" bytes, and Linux allows ").Int(maxIfaceNameLen).
		Str(". Linux would cut the name and could bind another device").String())
}

// SelectorNamesNoSingleDevice reports whether err, a refusal of ResolveDevice or
// Resolve, means the host was read and the selector is the thing to correct. Every
// other refusal is a lookup that did not answer.
func SelectorNamesNoSingleDevice(err error) bool {
	for _, answered := range []error{ErrInterfaceNotFound, errIfaceSelectorAmbiguous, errIfaceSelectorUnresolved} {
		if errors.Is(err, answered) {
			return true
		}
	}
	return false
}

// listenProblem words what every ListenDevice refusal has in common.
func listenProblem(service, name string) string {
	var tb textbuf.Buffer
	return tb.Str("service ").Str(service).Str(" cannot listen on interface ").Quoted(name).String()
}

// listenSelectorError names two commands, because the operator either corrects
// the selector or stops serving the interface. mac match is the selector it
// names: it wins over os-name, so setting it corrects both.
func listenSelectorError(service, name string, cause error) *opererr.Error {
	// The selector of a VLAN unit, such as lan.100, is on its parent's entry.
	entry, _, _ := strings.Cut(name, ".")
	var tb textbuf.Buffer
	fix := tb.Str("set interface ethernet ").Str(entry).
		Str(" mac match <mac-address>, with the address of one present device, or delete service ").
		Str(service).Str(" listen-interface ").Str(name).String()
	return opererr.Wrap(cause, listenProblem(service, name),
		"the os-name or mac match selector of that interface must name one present device, and ze binds no other device in its place. "+
			"`ze show interface` lists the devices", fix)
}

// listenLengthError sends the operator to another interface: no selector makes
// a longer device name bindable.
func listenLengthError(service, name string, cause error) *opererr.Error {
	var tb textbuf.Buffer
	fix := tb.Str("delete service ").Str(service).Str(" listen-interface ").Str(name).
		Str(", then set service ").Str(service).Str(" listen-interface <interface>, with an interface whose kernel device name has at most ").
		Int(maxIfaceNameLen).Str(" characters").String()
	return opererr.Wrap(cause, listenProblem(service, name),
		"its kernel device name is too long for Linux, and ze binds no other device in its place. "+
			"A VLAN device is named <parent device>.<vlan-id>, so a long parent name can leave no room for the VLAN id", fix)
}

// errNoListenBackend is the cause listenLookupError reports for
// ErrNoBackendLoaded, whose own fix is for a config with no interface section.
// A selector exists only in an interface section, so that fix is wrong here.
var errNoListenBackend = errors.New("no interface backend is loaded")

// listenLookupError explains a selector ze could not look up. It says nothing
// against the selector, which can be correct.
func listenLookupError(service, name string, cause error) *opererr.Error {
	if errors.Is(cause, ErrNoBackendLoaded) {
		return opererr.Wrap(errNoListenBackend, listenProblem(service, name),
			"ze has no interface backend loaded, so it cannot tell which device the os-name or mac match selector of that interface names, "+
				"and ze binds no other device in its place. The selector itself can be correct",
			"ze doctor, and correct what it reports about the interface section")
	}
	return opererr.Wrap(cause, listenProblem(service, name),
		"ze could not read the interfaces of this host, so it cannot tell which device the os-name or mac match selector of that interface names, "+
			"and ze binds no other device in its place. The selector itself can be correct",
		"ze show interface, and correct the failure it reports")
}
