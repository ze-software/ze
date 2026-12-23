// Design: docs/architecture/cli/command-namespacing.md -- features of the default instance that name an interface of another one
// Related: interface_use.go -- InterfaceUse, whose Values answer what this file reads

package networkinstance

import (
	"net"
	"net/netip"
	"net/url"
	"strings"
)

// ServerInterfaceUse answers the interface that the address of a configured
// server names, such as eth0 in fe80::1%eth0, as a value of an InterfaceUse of
// kind InterfaceUseName. It answers nothing for an address without a zone, and
// for a host name: such a server is reached by the routes of the default
// instance. server is an address, a host with a port, or a URL. path is the
// config path of the setting, as an operator types it. The caller owns the
// result. Safe for concurrent use.
func ServerInterfaceUse(server, path string) []InterfaceUseValue {
	address, err := netip.ParseAddr(serverHost(server))
	// refuse-by-default: guards ValidateInterfaceUses -- a host name and a wrong address name no interface, and the check of the leaf judges the text.
	if err != nil {
		return nil
	}
	if address.Zone() == "" {
		return nil
	}
	return []InterfaceUseValue{{Value: address.Zone(), Path: path}}
}

// serverHost answers the host of server without its port. A URL writes the
// percent sign of a zone as %25, and url.Parse decodes it.
func serverHost(server string) string {
	if strings.Contains(server, "://") {
		location, err := url.Parse(server)
		// refuse-by-default: guards ServerInterfaceUse -- a wrong URL has no host, and the check of the leaf refuses it.
		if err != nil {
			return ""
		}
		return location.Hostname()
	}
	host, _, err := net.SplitHostPort(server)
	// refuse-by-default: guards ServerInterfaceUse -- a text with no port is the host itself, and a client that adds the port accepts it in brackets.
	if err != nil {
		return strings.TrimSuffix(strings.TrimPrefix(server, "["), "]")
	}
	return host
}
