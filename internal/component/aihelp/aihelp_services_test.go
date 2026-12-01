package aihelp

import (
	"slices"
	"testing"

	// Include the environment schemas a full daemon can carry.
	_ "github.com/ze-software/ze/internal/component/api/grpc/yang"
	_ "github.com/ze-software/ze/internal/component/api/rest/yang"
	_ "github.com/ze-software/ze/internal/component/api/yang"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/bmp/yang"
	_ "github.com/ze-software/ze/internal/component/gnmi/yang"
	_ "github.com/ze-software/ze/internal/component/l2tp/yang"
	_ "github.com/ze-software/ze/internal/component/lg/yang"
	_ "github.com/ze-software/ze/internal/component/mcp/yang"
	_ "github.com/ze-software/ze/internal/component/mtu/yang"
	_ "github.com/ze-software/ze/internal/component/ssh/yang"
	_ "github.com/ze-software/ze/internal/component/web/yang"
	_ "github.com/ze-software/ze/internal/plugins/ntp/yang"
)

// TestAIHelpListsEveryEnvironmentService checks the ordered service catalog
// and the combined API entry that the CLI and MCP reference both expose.
//
// VALIDATES: one API entry lists both transports and the shared token, with
// the API owner's help, alongside all other registered environment services.
// PREVENTS: duplicate API entries or missing services after linking augments.
func TestAIHelpListsEveryEnvironmentService(t *testing.T) {
	services, err := Services()
	if err != nil {
		t.Fatalf("Services: %v", err)
	}

	names := make([]string, 0, len(services))
	for _, service := range services {
		names = append(names, service.Name)
	}
	wantNames := []string{
		"api-server", "backup", "bgp", "bmp", "chaos", "cli", "daemon",
		"exabgp", "gnmi", "l2tp", "log", "looking-glass", "mcp", "mtu",
		"ntp", "reactor", "ssh", "web",
	}
	if !slices.Equal(wantNames, names) {
		t.Fatalf("service names = %v, want %v", names, wantNames)
	}

	api := services[0]
	const wantHelp = "API engine settings (shared parent for the REST/gRPC transports)"
	if api.ShortHelp != wantHelp {
		t.Errorf("api-server help = %q, want %q", api.ShortHelp, wantHelp)
	}
	leaves := make([]string, 0, len(api.Leaves))
	for _, leaf := range api.Leaves {
		leaves = append(leaves, leaf.Name)
	}
	if want := []string{"grpc", "rest", "token"}; !slices.Equal(want, leaves) {
		t.Errorf("api-server children = %v, want %v", leaves, want)
	}
}
