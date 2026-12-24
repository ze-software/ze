// Design: docs/guide/api.md -- config session path words and list-name refusal
// Related: plugin_fixture_api_path_words.go -- fixture implementations

package fixture

import (
	"context"
	"fmt"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func init() {
	Register("plugin/rest-config-session-server-entry", restServerEntryFixture, StopsDaemon)
	Register("plugin/grpc-config-session-server-entry", grpcServerEntryFixture, StopsDaemon)
	Register("plugin/gnmi-set-list-name-refusal", gnmiListNameFixture, StopsDaemon)
}

func restServerEntryFixture(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("plugin/rest-config-session-server-entry needs a REST endpoint URL")
	}
	return Observe(ctx, "rest-server-entry", &sdk.Registration{}, func(ctx context.Context, plugin *sdk.Plugin) error {
		return restConfigSessionServerEntry(ctx, plugin, args[0])
	})
}

func grpcServerEntryFixture(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("plugin/grpc-config-session-server-entry needs listener address and certificate path")
	}
	return Observe(ctx, "grpc-server-entry", &sdk.Registration{}, func(ctx context.Context, plugin *sdk.Plugin) error {
		return grpcConfigSessionServerEntry(ctx, plugin, args[0], args[1])
	})
}

func gnmiListNameFixture(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("plugin/gnmi-set-list-name-refusal needs listener address and certificate path")
	}
	return Observe(ctx, "gnmi-list-name-refusal", &sdk.Registration{}, func(ctx context.Context, plugin *sdk.Plugin) error {
		return gnmiSetListNameRefusal(ctx, plugin, args[0], args[1])
	})
}
