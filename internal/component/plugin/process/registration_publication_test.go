// Design: docs/architecture/plugin/plugin-system.md -- concurrent Stage 1 publication.
package process

import (
	"net"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestProcessRegistrationPublishesCompleteRecords races a bounded publisher
// against a reader and requires every observed declaration to be a whole record.
// The race detector also proves publication synchronizes the record's contents.
func TestProcessRegistrationPublishesCompleteRecords(t *testing.T) {
	proc := NewProcess(plugin.PluginConfig{})
	start := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for index := range 4096 {
			proc.SetRegistration(&plugin.PluginRegistration{
				Name:   "published",
				Claims: []string{"published"},
			})
			if index == 0 {
				close(start)
			}
		}
	}()
	<-start
	for range 4096 {
		registration := proc.Registration()
		if registration == nil {
			t.Error("publication returned no declaration")
			continue
		}
		if registration.Name != "published" {
			t.Error("publication exposed an incomplete declaration name")
		}
		if len(registration.Claims) != 1 || registration.Claims[0] != "published" {
			t.Error("publication exposed an incomplete declaration")
		}
	}
	<-done
}

// TestHeldBusSchemaFollowsConnection checks both InitConns paths and delayed
// publication from an old connection. A completed Stage 1 owns even an empty
// declaration on the same connection.
func TestHeldBusSchemaFollowsConnection(t *testing.T) {
	p := NewProcess(plugin.PluginConfig{Name: "held"})
	attach := func() {
		local, remote := net.Pipe()
		t.Cleanup(func() { _ = remote.Close() })
		p.attachTransportLocked(local)
		require.NoError(t, p.InitConns())
		conn := p.Conn()
		t.Cleanup(func() { _ = conn.Close() })
	}
	attach()
	first := p.Conn()
	sends := []rpc.MessageSendDecl{{Message: "held:route", Tags: []rpc.MessageTagDecl{{Name: "source"}}}}
	families := []rpc.FamilyDecl{{Name: "ipv4/held", AFI: 1, SAFI: 242}}
	p.HoldConfigDeclarations(first, sends, families)
	require.Equal(t, families, p.HeldFamilyDeclarations())
	require.NoError(t, p.InitConns())
	_, held := p.BootBusRegistration()
	require.Equal(t, sends, held, "initializing an existing connection preserves its own schema")
	attach()
	p.HoldConfigDeclarations(first, sends, families)
	require.Empty(t, p.HeldFamilyDeclarations())
	_, held = p.BootBusRegistration()
	require.Empty(t, held, "neither the original hold nor its delayed read belongs to the replacement")
	second := p.Conn()
	p.HoldConfigDeclarations(second, sends, families)
	live := &plugin.PluginRegistration{Done: true}
	p.SetRegistration(live)
	require.Equal(t, families, p.HeldFamilyDeclarations(), "the family identity stays readable while Stage 1 checks the config")
	p.ReleaseHeldFamilies()
	p.HoldConfigDeclarations(second, sends, families)
	reg, held := p.BootBusRegistration()
	require.Same(t, live, reg)
	require.Empty(t, p.HeldFamilyDeclarations())
	require.Empty(t, held, "publication retires the hold even if the live declaration has no sends")
}

// TestProcessRegistrationPreservesAbsence checks the zero value, constructor
// and explicit nil publication without changing the borrowed record's identity.
func TestProcessRegistrationPreservesAbsence(t *testing.T) {
	var zero Process
	if zero.Registration() != nil {
		t.Error("zero Process has a declaration")
	}
	proc := NewProcess(plugin.PluginConfig{})
	if proc.Registration() == nil {
		t.Error("new Process has no initial declaration")
	}
	proc.SetRegistration(nil)
	if proc.Registration() != nil {
		t.Error("nil publication retained a declaration")
	}
	registration := &plugin.PluginRegistration{Name: "published"}
	proc.SetRegistration(registration)
	if proc.Registration() != registration {
		t.Error("publication changed the borrowed declaration")
	}
}
