// Design: docs/architecture/mcp/overview.md -- doctor check registration for the mcp component
// Related: doctor.go -- checkMCPTLSMaterial, the check registered here
// Related: metrics.go -- registerMCPMetrics registers the source access refusal counter
//
// The mcp component is not a plugin, so it registers through the component
// path (diagnostic.RegisterDoctorCheck) rather than a plugin Registration's
// DoctorChecks field. Keeping the check and its registration under
// internal/component/mcp means removing the component removes its diagnostic
// with it.

package mcp

import (
	"net/url"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

const mcpLoopbackIP = "127.0.0.1"

// mcpListenerSourceSpec resolves Option A (source-address listener and
// source-listener <name>) against declared environment mcp server entries,
// honoring the bind-remote false loopback clamp.
var mcpListenerSourceSpec = config.ListenerSourceSpec{
	ServicePath: "environment mcp",
	Listeners:   mcpListenerCandidatesFromTree,
}

func init() {
	if err := config.RegisterServiceBlock("environment/mcp", "MCP server"); err != nil {
		panic("BUG: mcp: service block registration: " + err.Error())
	}
	if err := config.RegisterServiceBlock("environment/mcp/server[*]", "MCP server listener"); err != nil {
		panic("BUG: mcp: listener block registration: " + err.Error())
	}
	// The MCP server binds each listener to the VRF device of its instance and
	// serves 127.0.0.1 only unless bind-remote is true (AC-13).
	config.RegisterListenerInstances("mcp")
	config.RegisterListenerLoopbackClamp("mcp", mcpLoopbackClamp)

	if err := config.RegisterSourceAddress(config.SourceAddressRegistration{
		Name:    "mcp-oauth-source-address",
		Path:    "environment/mcp/oauth",
		Service: "MCP server",
		Feature: "an outbound connection to the MCP OAuth authorization server",
		Target: func(node *config.Tree, _ string) string {
			target, _ := node.Get("authorization-server")
			return oauthTargetHost(target)
		},
		Required: func(node *config.Tree, _ string) bool {
			target, _ := node.Get("authorization-server")
			return target != ""
		},
		Listener:   &mcpListenerSourceSpec,
		WholeBlock: true,
	}); err != nil {
		panic("BUG: mcp: source-address registration: " + err.Error())
	}

	// A refusal is a programmer error in the declaration beside it -- a
	// duplicate name, a phase that does not exist, a code without the doctor
	// prefix -- and none of them can be reached from a config or a peer, so it
	// stops the process rather than leaving `ze doctor` quietly short of a check.
	if err := diagnostic.RegisterDoctorCheck(mcpTLSDoctorCheck); err != nil {
		panic("BUG: mcp doctor check registration refused: " + err.Error())
	}
	registerMCPMetrics()
}

// mcpLoopbackClamp reports that environment mcp serves 127.0.0.1 only unless
// bind-remote is true, so named network instances refuse MCP entries without
// bind-remote true (AC-13).
func mcpLoopbackClamp(serviceTree *config.Tree) (clamped bool, reason, fix string) {
	if serviceTree != nil {
		if v, ok := serviceTree.Get("bind-remote"); ok && v == "true" {
			return false, "", ""
		}
	}
	return true, "environment mcp serves 127.0.0.1 only without bind-remote true", "set environment mcp bind-remote true"
}

// mcpListenerCandidatesFromTree returns each declared environment mcp server
// entry's name and effective binding IP, clamping to 127.0.0.1 when bind-remote
// is false (matching config.extractMCPBlock).
func mcpListenerCandidatesFromTree(root *config.Tree) []config.ListenerCandidate {
	if root == nil {
		return nil
	}
	envBlock := root.GetContainer("environment")
	if envBlock == nil {
		return nil
	}
	mcpBlock := envBlock.GetContainer("mcp")
	if mcpBlock == nil {
		return nil
	}
	bindRemoteLeaf, _ := mcpBlock.Get("bind-remote")
	bindRemote := bindRemoteLeaf == "true"
	servers := mcpBlock.GetListOrdered("server")
	if len(servers) == 0 {
		return nil
	}
	out := make([]config.ListenerCandidate, 0, len(servers))
	for _, srv := range servers {
		ip := mcpLoopbackIP // YANG default for environment mcp server ip
		if v, ok := srv.Value.Get("ip"); ok && v != "" {
			ip = v
		}
		if !bindRemote {
			ip = mcpLoopbackIP
		}
		out = append(out, config.ListenerCandidate{Name: srv.Key, IP: ip})
	}
	return out
}

// oauthTargetHost extracts the host (without port or brackets) from an OAuth
// URL so family checks compare IP literals directly and leave hostnames to
// dial time.
func oauthTargetHost(raw string) string {
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	if host := u.Hostname(); host != "" {
		return host
	}
	return raw
}
