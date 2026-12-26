// Design: docs/architecture/iface/management.md -- network instances and the sockets in them
// Related: ../vrfnet/endpoint.go -- Endpoint, a network instance and an address in it

package network

import (
	"fmt"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// DefaultInstanceEndpoints names each of addresses in the default network instance, in the
// same order. It answers nil when there is none.
//
// A server that opens its listeners in the default instance only reports them through it. An
// empty address names no socket, so a caller MUST refuse one before: here it is a Ze defect.
func DefaultInstanceEndpoints(addresses []string) []vrfnet.Endpoint {
	if len(addresses) == 0 {
		return nil
	}
	endpoints := make([]vrfnet.Endpoint, 0, len(addresses))
	for _, address := range addresses {
		endpoint, err := vrfnet.NewEndpoint(networkinstance.DefaultScope(), address)
		if err != nil {
			panic("BUG: network: a listener of the default network instance: " + err.Error())
		}
		endpoints = append(endpoints, endpoint)
	}
	return endpoints
}

// DefaultInstanceAddresses answers the address of each endpoint, in the same order, for a
// server that opens its listeners in the default network instance only. service is the config
// block of that server, such as "environment web".
//
// It refuses the whole list when one endpoint is in a named instance: a server that opened
// the address alone would serve it in an instance the operator did not choose.
func DefaultInstanceAddresses(service string, endpoints []vrfnet.Endpoint) ([]string, error) {
	addresses := make([]string, 0, len(endpoints))
	for _, endpoint := range endpoints {
		if err := endpoint.Validate(); err != nil {
			return nil, fmt.Errorf("a listener of %s: %w", service, err)
		}
		if !endpoint.Scope().IsDefault() {
			return nil, refuseNamedInstance(service, endpoint)
		}
		addresses = append(addresses, endpoint.Address())
	}
	return addresses, nil
}

// refuseNamedInstance is the answer of a server that cannot open endpoint in its instance.
func refuseNamedInstance(service string, endpoint vrfnet.Endpoint) error {
	var problem, fix textbuf.Buffer
	return opererr.New(
		problem.Str("the listener ").Str(endpoint.String()).Str(" of ").Str(service).Str(" cannot open").String(),
		"this service opens its listeners in the default network instance only",
		fix.Str("delete ").Str(service).Str(" server <name> network-instance").String(),
	)
}
