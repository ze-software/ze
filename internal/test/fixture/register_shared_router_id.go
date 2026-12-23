// Design: docs/architecture/testing/runner-architecture.md -- compiled fixtures the .ci runner starts.

package fixture

import (
	"context"
	"fmt"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func init() {
	Register("plugin/shared-router-id-default-warns", func(ctx context.Context, _ []string) error {
		return Observe(ctx, "shared-router-id-test", &sdk.Registration{}, sharedRouterIDDefaultWarns)
	}, StopsDaemon)
}

// sharedRouterIDDefaultWarns waits until Ze sent both neighbors their
// initial-sync End-of-RIB, so both sessions are Established, then reads the one
// shared router-id warning.
func sharedRouterIDDefaultWarns(ctx context.Context, p *sdk.Plugin) error {
	if err := waitPeersEOR08(ctx, p, "peer4", "peer6"); err != nil {
		return err
	}
	data, err := plugin16DoneMap(ctx, p, "show warnings", "warnings")
	if err != nil {
		return err
	}
	warnings, ok := data["warnings"].([]any)
	if !ok {
		return fmt.Errorf("show warnings answered no list: %v", data)
	}
	var shared []map[string]any
	for _, value := range warnings {
		warning, isMap := value.(map[string]any)
		if isMap && warning["code"] == "doctor-bgp-router-id-shared" {
			shared = append(shared, warning)
		}
	}
	if len(shared) != 1 {
		return fmt.Errorf("want one doctor-bgp-router-id-shared warning, got %v", warnings)
	}
	if fix := shared[0]["fix"]; fix != "set bgp session allow-shared-router-id true" {
		return fmt.Errorf("the warning's fix is %v", fix)
	}
	detail, ok := shared[0]["detail"].(map[string]any)
	if !ok {
		return fmt.Errorf("the warning carries no detail: %v", shared[0])
	}
	if detail["router-id"] != "1.2.3.5" {
		return fmt.Errorf("the warning names router-id %v, want 1.2.3.5", detail["router-id"])
	}
	return nil
}
