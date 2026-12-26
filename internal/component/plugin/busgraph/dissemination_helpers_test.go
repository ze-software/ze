// Design: docs/architecture/api/architecture.md -- test helpers for dissemination validation unit tests.

package busgraph

import (
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const disseminationTestNamespace = "dissemination-test"
const disseminationTestRole = "selected-output"

func disseminationTestDeclaration() rpc.DisseminationDecl {
	return rpc.DisseminationDecl{
		Namespace:          disseminationTestNamespace,
		Role:               disseminationTestRole,
		SourceReceive:      []string{"update-received", "state"},
		DestinationReceive: []string{"state", "refresh", "update-sent"},
		DestinationSend:    []string{"update"},
	}
}

func disseminationTestProcess(name string, explicit bool) DisseminationProcess {
	process := DisseminationProcess{Name: name, Declarations: []rpc.DisseminationDecl{disseminationTestDeclaration()}}
	if explicit {
		process.Claims = []string{disseminationTestRole}
	}
	return process
}

func init() {
	if err := events.RegisterNamespace(disseminationTestNamespace, "state", "refresh", "raw"); err != nil {
		panic("BUG: busgraph: register dissemination test namespace: " + err.Error())
	}
	if err := events.RegisterMessage(disseminationTestNamespace, "update", events.DirectionTagDef()); err != nil {
		panic("BUG: busgraph: register dissemination test update message: " + err.Error())
	}
	if _, ok := events.LookupMessage("bgp:update"); !ok {
		if err := events.RegisterMessage("bgp", "update", events.DirectionTagDef()); err != nil {
			panic("BUG: busgraph: register test bgp:update message: " + err.Error())
		}
	}
}

func disseminationMsg(name string) string {
	return disseminationTestNamespace + ":" + name
}

func disseminationTestSends() []rpc.MessageSendDecl {
	return []rpc.MessageSendDecl{
		{Message: disseminationMsg("update"), Tags: []rpc.MessageTagDecl{{Name: events.TagDirection, Values: []string{events.DirectionReceived, events.DirectionSent}}}},
		{Message: disseminationMsg("raw")},
	}
}

func disseminationTestReceives() []rpc.MessageReceiveDecl {
	return []rpc.MessageReceiveDecl{
		{Message: disseminationMsg("update"), Tags: []rpc.MessageTagDecl{{Name: events.TagDirection, Values: []string{events.DirectionReceived, events.DirectionSent}}}},
		{Message: disseminationMsg("state")},
		{Message: disseminationMsg("refresh")},
	}
}

func disseminationEndpointInput(name string, block plugin.BusBlock) BusParticipantInput {
	return BusParticipantInput{
		Path:         plugin.EndpointPath(name),
		EndpointName: name,
		Sends:        disseminationTestSends(),
		Receives:     disseminationTestReceives(),
		OwnBlock:     block,
	}
}
