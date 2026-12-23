// Design: docs/architecture/doctor-and-health-checks.md -- "Discovery beats enumeration", the endpoints of a server that names its interfaces
// Related: checks_listener.go -- collectAllListeners, which reads them, tftpListeners, and the bind probe

package doctor

import (
	"errors"
	"fmt"
	"net"
	"net/netip"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// imageServerService names the image server's config block and its listeners.
const imageServerService = "image-server"

// errNoIPv4Address is the answer for a device that is present and holds no
// IPv4 address. A server that binds the device, not an address, still serves it.
var errNoIPv4Address = errors.New("it holds no IPv4 address")

// imageDeviceIPv4 reads the first IPv4 address of a kernel device. It is a
// variable so a test can stand in a host's devices; nothing else assigns it.
var imageDeviceIPv4 = deviceIPv4

// interfaceServer is a server that listens only on the interfaces its
// listen-interface leaf names.
type interfaceServer struct {
	// block is its config block under `service`.
	block string
	// subject names it at the start of a finding.
	subject string
	// code is the diagnostic code of its findings.
	code string
	// advice says what an interface that is not served costs, and what the
	// operator can do about it.
	advice string
	// endpoint answers what the server binds for one kernel device, or why it
	// can bind nothing there.
	endpoint func(block *config.Tree, device string) (serviceListener, error)
}

// imageListeners returns one endpoint for each listen-interface of an enabled
// image server, on the first IPv4 address of its device, which is the address
// the server binds.
func imageListeners(tree *config.Tree) ([]serviceListener, []diagnostic.Diagnostic) {
	return namedInterfaceListeners(tree, interfaceServer{
		block:   imageServerService,
		subject: "the image server",
		code:    codeDoctorImageListen,
		advice: "Clients on that network cannot download an image. " +
			"Give the interface an IPv4 address, or name another interface in its place",
		endpoint: func(block *config.Tree, device string) (serviceListener, error) {
			address, err := imageDeviceIPv4(device)
			if err != nil {
				return serviceListener{}, err
			}
			port := valueOrDefault(block, "listen-port", "80")
			return tcpListener(imageServerService, address.String(), port, codeDoctorImageListen), nil
		},
	})
}

// namedInterfaceListeners returns one endpoint for each listen-interface of an
// enabled server. An interface the server cannot bind gives a finding in place
// of an endpoint.
//
// An enabled server that names no interface gives neither: the config
// validator refuses that block, and a second report here would repeat it.
func namedInterfaceListeners(tree *config.Tree, server interfaceServer) ([]serviceListener, []diagnostic.Diagnostic) {
	block := getContainerPath(tree, "service", server.block)
	if !configEnabled(block, false) {
		return nil, nil
	}
	var listeners []serviceListener
	var diags []diagnostic.Diagnostic
	for _, name := range block.GetSlice("listen-interface") {
		// The server drops an empty name, so there is no interface to check.
		if name == "" {
			continue
		}
		// The CLI process has no iface backend, so the os-name and mac match
		// selectors are read from the config tree, as the DHCP server's check
		// reads them.
		device, selector := iface.SelectedNetDevice(tree, name)
		if selector != nil {
			diags = append(diags, server.selectorFinding(name, selector))
			continue
		}
		listener, err := server.endpoint(block, device)
		if err != nil {
			diags = append(diags, server.interfaceFinding(name, device, err))
			continue
		}
		listeners = append(listeners, listener)
	}
	return listeners, diags
}

// listenInterfacePath is the config path the interface findings name.
func (s interfaceServer) listenInterfacePath() string {
	return "service/" + s.block + "/listen-interface"
}

// selectorFinding is the finding for a listen-interface whose os-name or mac
// match selector names no single device. It keeps the severity and the fix of
// the selector's own finding.
func (s interfaceServer) selectorFinding(name string, selector *diagnostic.Diagnostic) diagnostic.Diagnostic {
	var tb textbuf.Buffer
	return diagnostic.Diagnostic{
		Code:     s.code,
		Severity: selector.Severity,
		Message: tb.Str(s.subject).Str(" cannot listen on interface ").Str(name).
			Str(", because it has no single device to use: ").Str(selector.Message).String(),
		Path: s.listenInterfacePath(),
		Fix:  selector.Fix,
	}
}

// interfaceFinding is the finding for a listen-interface whose device the
// server cannot bind. It is a warning, as a failed probe is: the server still
// serves its other interfaces, and the device or its address can arrive later.
func (s interfaceServer) interfaceFinding(name, device string, cause error) diagnostic.Diagnostic {
	var message, fix textbuf.Buffer
	message.Str(s.subject).Str(" cannot listen on interface ").Str(name)
	if device != name {
		message.Str(" (kernel device ").Str(device).Byte(')')
	}
	message.Str(": ").Err(cause).Str(". ").Str(s.advice)
	return diagnostic.Diagnostic{
		Code:     s.code,
		Severity: diagnostic.SeverityWarning,
		Message:  message.String(),
		Path:     s.listenInterfacePath(),
		Fix: fix.Str("set service ").Str(s.block).Str(" listen-interface <interface>\n").
			Str("delete service ").Str(s.block).Str(" listen-interface ").Str(name).String(),
	}
}

// deviceIPv4 returns the first IPv4 address the kernel device holds, and
// errNoIPv4Address when the device is present without one.
func deviceIPv4(device string) (netip.Addr, error) {
	link, err := net.InterfaceByName(device)
	if err != nil {
		return netip.Addr{}, fmt.Errorf("the device was not found on this host (%w)", err)
	}
	addresses, err := link.Addrs()
	if err != nil {
		return netip.Addr{}, fmt.Errorf("its addresses could not be read (%w)", err)
	}
	for _, address := range addresses {
		network, isNetwork := address.(*net.IPNet)
		if !isNetwork {
			continue
		}
		ip, valid := netip.AddrFromSlice(network.IP)
		if !valid {
			continue
		}
		if ip = ip.Unmap(); ip.Is4() {
			return ip, nil
		}
	}
	return netip.Addr{}, errNoIPv4Address
}
