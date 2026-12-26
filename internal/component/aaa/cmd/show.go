// Design: docs/architecture/api/commands.md -- show aaa accounting and show aaa servers handlers
// Design: docs/architecture/aaa-tacacs.md -- the servers show aaa servers lists
// Related: ../server_states.go -- ServerStates, the rows of show aaa servers

// Package cmd registers engine-side RPC handlers for the AAA component's
// CLI surface. The handlers reach the backends through aaa.AAAAccountingData()
// and aaa.ServerStates() rather than importing a backend directly.
package cmd

import (
	"time"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

const (
	cmdShowAAAAccounting = "show aaa accounting"
	cmdShowAAAServers    = "show aaa servers"
)

// The keys of one show aaa servers row, and the two values of its state.
const (
	keyProtocol  = "protocol"
	keyPurpose   = "purpose"
	keyServer    = "server"
	keyState     = "state"
	keyCause     = "cause"
	keySince     = "since"
	keyNextCheck = "next-check"

	stateUp   = "up"
	stateDown = "down"
)

func init() {
	command.RegisterShape([]string{cmdShowAAAAccounting}, command.ShapeDoc)
	command.RegisterAddressFields([]string{cmdShowAAAAccounting})
	command.RegisterShape([]string{cmdShowAAAServers}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowAAAServers},
		command.ColumnOrder{keyProtocol, keyPurpose, keyServer, keyState, keyCause, keySince, keyNextCheck})
	// A server is "host:port", which the address operators do not read.
	command.RegisterAddressFields([]string{cmdShowAAAServers})
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{
			WireMethod: "ze-aaa:show-accounting",
			Handler:    handleShowAAAAccounting,
		},
		plugindispatch.RPCRegistration{
			WireMethod: "ze-aaa:show-servers",
			Handler:    handleShowAAAServers,
		},
	)
}

func handleShowAAAAccounting(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	data := aaa.AAAAccountingData()
	if data == nil {
		return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map{"dropped-records": uint64(0)}}, nil
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map(data)}, nil
}

// handleShowAAAServers answers the RADIUS and TACACS+ servers in use. With none
// configured the list is empty.
func handleShowAAAServers(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	states := aaa.ServerStates()
	rows := make([]plugin.Map, 0, len(states))
	for _, state := range states {
		rows = append(rows, serverRow(state))
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map{"servers": rows}}, nil
}

// serverRow renders one server. A server that is up has no cause and no next
// check, and its row says so with two nulls.
func serverRow(state aaa.ServerState) plugin.Map {
	row := plugin.Map{
		keyProtocol:  state.Protocol,
		keyPurpose:   state.Purpose,
		keyServer:    state.Address,
		keyState:     stateUp,
		keyCause:     nil,
		keySince:     state.Since.UTC().Format(time.RFC3339),
		keyNextCheck: nil,
	}
	if state.Down {
		row[keyState] = stateDown
		row[keyCause] = state.Cause
		row[keyNextCheck] = state.NextCheck.UTC().Format(time.RFC3339)
	}
	return row
}
