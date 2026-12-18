// Fixture: registrations whose wire method is one step away from the literal.
package wires

import (
	"errors"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

// keyedRow is an element a function returns in a keyed list.
type keyedRow struct {
	wireMethod string
	path       string
}

func keyedRows() []keyedRow {
	return []keyedRow{
		{wireMethod: "ze-wires:keyed-one", path: "show keyed one"},
		{path: "show keyed two", wireMethod: "ze-wires:keyed-two"},
		{wireMethod: computed(), path: "show keyed computed"},
	}
}

// registerKeyed registers one RPC per element of a list a call returned.
func registerKeyed() []pluginserver.RPCRegistration {
	rows := keyedRows()
	registrations := make([]pluginserver.RPCRegistration, 0, len(rows))
	for _, row := range rows {
		registrations = append(registrations, pluginserver.RPCRegistration{
			WireMethod: row.wireMethod,
			Handler:    forwardKeyed(row),
		})
	}
	return registrations
}

func forwardKeyed(row keyedRow) pluginserver.Handler {
	return func(_ *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		return nil, errors.New("keyed refused: " + row.path)
	}
}

// unkeyedRow is an element of a list its loop ranges in place.
type unkeyedRow struct {
	path, method string
	scope        int
}

func (row *unkeyedRow) handle(_ *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return nil, errors.New("unkeyed refused: " + row.path)
}

// registerUnkeyed registers one RPC per unkeyed element.
func registerUnkeyed() {
	for _, row := range []unkeyedRow{
		{"show unkeyed one", "ze-wires:unkeyed-one", 1},
		{"show unkeyed two", "ze-wires:unkeyed-two", 2},
	} {
		pluginserver.RegisterRPCs(pluginserver.RPCRegistration{WireMethod: row.method, Handler: row.handle})
	}
}

// heldRows is a list a package variable holds.
var heldRows = []keyedRow{{wireMethod: "ze-wires:held", path: "show held"}}

func registerHeld() {
	for _, row := range heldRows {
		pluginserver.RegisterRPCs(pluginserver.RPCRegistration{WireMethod: row.wireMethod, Handler: forwardKeyed(row)})
	}
}

const wireProxyOne = "ze-wires:proxy-one"

// registerProxies calls the function that builds one registration per call.
func registerProxies() {
	pluginserver.RegisterRPCs(
		proxyRPC("show proxy one", wireProxyOne),
		proxyRPC("show proxy two", "ze-wires:proxy-two"),
		proxyRPC("show proxy computed", computed()),
	)
}

func proxyRPC(path, wireMethod string) pluginserver.RPCRegistration {
	return pluginserver.RPCRegistration{
		WireMethod: wireMethod,
		Handler: func(_ *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
			return nil, errors.New("proxy refused: " + path)
		},
	}
}

// registerRewritten writes to the element and to the parameter before it
// registers them, so neither the list nor the call names the wire method.
func registerRewritten() {
	for _, row := range []keyedRow{{wireMethod: "ze-wires:rewritten-row", path: "show rewritten"}} {
		row.wireMethod = computed()
		pluginserver.RegisterRPCs(pluginserver.RPCRegistration{WireMethod: row.wireMethod, Handler: forwardKeyed(row)})
	}
	registerRewrittenParam("ze-wires:rewritten-param")
}

func registerRewrittenParam(wire string) {
	wire = computed()
	pluginserver.RegisterRPCs(pluginserver.RPCRegistration{WireMethod: wire, Handler: forwardKeyed(keyedRow{})})
}

func computed() string { return "ze-wires:computed" }
