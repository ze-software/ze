package repo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testBinapiInterfaceBA = `package interfaces

import "go.fd.io/govpp/api"

type CreateLoopback struct{}

func (*CreateLoopback) GetMessageName() string        { return "create_loopback" }
func (*CreateLoopback) GetMessageType() api.MessageType { return api.RequestMessage }

type SwInterfaceDetails struct{}

func (*SwInterfaceDetails) GetMessageName() string        { return "sw_interface_details" }
func (*SwInterfaceDetails) GetMessageType() api.MessageType { return api.ReplyMessage }

type SwInterfaceEvent struct{}

func (*SwInterfaceEvent) GetMessageName() string        { return "sw_interface_event" }
func (*SwInterfaceEvent) GetMessageType() api.MessageType { return api.EventMessage }

type SwInterfaceRxPlacementDetails struct{}

func (*SwInterfaceRxPlacementDetails) GetMessageName() string        { return "sw_interface_rx_placement_details" }
func (*SwInterfaceRxPlacementDetails) GetMessageType() api.MessageType { return api.RequestMessage }
`

const testBinapiMemclntBA = `package memclnt

import "go.fd.io/govpp/api"

type ControlPing struct{}

func (*ControlPing) GetMessageName() string        { return "control_ping" }
func (*ControlPing) GetMessageType() api.MessageType { return api.RequestMessage }

type ControlPingReply struct{}

func (*ControlPingReply) GetMessageName() string        { return "control_ping_reply" }
func (*ControlPingReply) GetMessageType() api.MessageType { return api.ReplyMessage }
`

// VALIDATES: checkVPPStubParity reports missing RequestMessage handlers and
// missing binapi imports in vppstub*.go, ignores Reply/Details/Event
// types, and passes against the real repository tree.
// PREVENTS: a production GoVPP request type being added without a native stub
// handler or package import, or non-request types causing false positives.
func TestVPPStubParityFailsOnMissingAndIgnoresNonRequest(t *testing.T) {
	t.Run("missing handler", func(t *testing.T) {
		root := tree(t, map[string]string{
			"go.mod": "module github.com/ze-software/ze\n",
			"vendor/go.fd.io/govpp/binapi/interface/interface.ba.go": testBinapiInterfaceBA,
			"internal/plugins/iface/vpp/use.go": `package ifacevpp
import interfaces "go.fd.io/govpp/binapi/interface"
func create() any { return &interfaces.CreateLoopback{} }
`,
			"internal/test/vppstub/vppstub.go": `package vppstub
import _ "go.fd.io/govpp/binapi/interface"
func handleStub(name string) {
	switch name {
	case "control_ping":
	}
}
`,
		})
		findings, err := checkVPPStubParity(root)
		if err != nil {
			t.Fatalf("checkVPPStubParity: %v", err)
		}
		if len(findings) != 1 {
			t.Fatalf("findings = %+v, want 1", findings)
		}
		if !strings.Contains(findings[0].Message, "create_loopback") {
			t.Fatalf("finding = %q, want missing create_loopback", findings[0].Message)
		}
		if findings[0].Severity != severityIssue {
			t.Fatalf("severity = %q, want %q", findings[0].Severity, severityIssue)
		}
	})

	t.Run("missing binapi import", func(t *testing.T) {
		root := tree(t, map[string]string{
			"go.mod": "module github.com/ze-software/ze\n",
			"vendor/go.fd.io/govpp/binapi/interface/interface.ba.go": testBinapiInterfaceBA,
			"internal/plugins/iface/vpp/use.go": `package ifacevpp
import ifaceapi "go.fd.io/govpp/binapi/interface"
func create() any { return &ifaceapi.CreateLoopback{} }
`,
			"internal/test/vppstub/vppstub.go": `package vppstub
func handleStub(name string) {
	switch name {
	case "create_loopback":
	}
}
`,
		})
		findings, err := checkVPPStubParity(root)
		if err != nil {
			t.Fatalf("checkVPPStubParity: %v", err)
		}
		if len(findings) != 1 {
			t.Fatalf("findings = %+v, want 1", findings)
		}
		if !strings.Contains(findings[0].Message, "go.fd.io/govpp/binapi/interface") {
			t.Fatalf("finding = %q, want missing import", findings[0].Message)
		}
	})

	t.Run("ignores non-request types", func(t *testing.T) {
		root := tree(t, map[string]string{
			"go.mod": "module github.com/ze-software/ze\n",
			"vendor/go.fd.io/govpp/binapi/interface/interface.ba.go": testBinapiInterfaceBA,
			"vendor/go.fd.io/govpp/binapi/memclnt/memclnt.ba.go":     testBinapiMemclntBA,
			"internal/plugins/iface/vpp/use.go": `package ifacevpp
import (
	"go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/memclnt"
)
func observe() []any {
	return []any{
		&interfaces.SwInterfaceDetails{},
		&interfaces.SwInterfaceEvent{},
		&interfaces.SwInterfaceRxPlacementDetails{},
		&memclnt.ControlPingReply{},
	}
}
`,
			"internal/test/vppstub/vppstub.go": `package vppstub
`,
		})
		findings, err := checkVPPStubParity(root)
		if err != nil {
			t.Fatalf("checkVPPStubParity: %v", err)
		}
		if len(findings) != 0 {
			t.Fatalf("findings = %+v, want 0 for non-RequestMessage types", findings)
		}
	})

	t.Run("real repository tree", func(t *testing.T) {
		realRoot := repoTestRoot(t)
		findings, err := checkVPPStubParity(realRoot)
		if err != nil {
			t.Fatalf("checkVPPStubParity(realRoot): %v", err)
		}
		if len(findings) != 0 {
			t.Fatalf("real repository tree has %d VPP stub parity issue(s): %+v", len(findings), findings)
		}
	})
}

func repoTestRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			if _, err := os.Stat(filepath.Join(dir, "feature-gates.txt")); err == nil {
				return dir
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("cannot locate repository root")
		}
		dir = parent
	}
}
