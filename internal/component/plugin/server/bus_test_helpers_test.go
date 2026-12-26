// Design: docs/architecture/api/architecture.md -- shared bus message test fixtures for plugin/server tests
// Related: bus_op_gate_test.go -- runtime bus send-gate tests using test message definitions
// Related: bus_runtime_tag_test.go -- runtime tag delivery tests using test message definitions

package server

import (
	"testing"

	"github.com/ze-software/ze/internal/core/events"
)

const (
	testNSProto = "busproto"
	testNSAcme  = "busacme"

	testMsgState       = testNSProto + ":state"
	testMsgUpdate      = testNSProto + ":update"
	testMsgRefresh     = testNSProto + ":refresh"
	testMsgRaw         = testNSProto + ":raw"
	testMsgRouteChange = testNSProto + ":route-change"
	testMsgAcmeAlert   = testNSAcme + ":alert"
)

func registerTestBusMessages(tb testing.TB) {
	tb.Helper()
	defs := []events.MessageDef{
		{Namespace: testNSProto, Name: "state"},
		{Namespace: testNSProto, Name: "update", Tags: []events.TagDef{events.DirectionTagDef()}},
		{Namespace: testNSProto, Name: "refresh", Tags: []events.TagDef{events.DirectionTagDef()}},
		{Namespace: testNSProto, Name: "raw"},
		{
			Namespace: testNSProto,
			Name:      "route-change",
			Tags: []events.TagDef{
				{Name: "source", Values: []string{"proto", "static", "connected"}},
				{Name: "scope"},
			},
		},
		{Namespace: testNSAcme, Name: "alert"},
	}
	for _, def := range defs {
		if err := events.RegisterMessageDef(def); err != nil {
			tb.Fatalf("RegisterMessageDef(%s): %v", def.FullName(), err)
		}
	}
}
