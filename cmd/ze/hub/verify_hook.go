// Design: docs/architecture/config/transaction-protocol.md -- hub live verify-only and origin-carrying reload hooks
// Related: verify_origin.go -- VerifyCandidateConfig and resolveVerifyOrigin
// Related: main_reload.go -- parseReloadConfigText reused for candidate parsing

package hub

import (
	"context"

	"github.com/ze-software/ze/internal/component/api"
	zepki "github.com/ze-software/ze/internal/component/pki"
	zePlugin "github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type liveVerifyFunc func(ctx context.Context, origin sourceaccess.CommitOrigin, candidate string) ([]rpc.VerifyWarning, error)

// newReloadWithOriginFunc adapts configOwner.Reload so interactive and API
// surfaces carry their trusted CommitOrigin into the reload transaction.
func newReloadWithOriginFunc(configOwner *configMutationOwner) func(sourceaccess.CommitOrigin) error {
	if configOwner == nil {
		return nil
	}
	return func(origin sourceaccess.CommitOrigin) error {
		return configOwner.Reload(sourceaccess.WithCommitOrigin(context.Background(), origin))
	}
}

// newLiveVerifyHook builds the hub's non-mutating live verify-only hook for
// SSH, Web, and API `commit verify`. It parses candidate through the same
// parseReloadConfigText path used by live reloads and invokes
// VerifyCandidateConfig with origin attached to ctx.
func newLiveVerifyHook(
	s *pluginserver.Server,
	configPath string,
	plugins []string,
	started []zePlugin.PluginConfig,
	running func() map[string]any,
	bootCA zepki.LocalCASource,
) liveVerifyFunc {
	if s == nil {
		return nil
	}
	return func(ctx context.Context, origin sourceaccess.CommitOrigin, candidate string) ([]rpc.VerifyWarning, error) {
		var accepted map[string]any
		if running != nil {
			accepted = running()
		}
		result, err := parseReloadConfigText(candidate, configPath, plugins, started, accepted, bootCA)
		if err != nil {
			return nil, err
		}
		verifyCtx := sourceaccess.WithCommitOrigin(ctx, origin)
		return VerifyCandidateConfig(verifyCtx, s, result.Tree.ToRunningMap(), result.CandidateSelection)
	}
}

func newWebLiveVerifyHook(fn liveVerifyFunc) func(sourceaccess.CommitOrigin, string) ([]rpc.VerifyWarning, error) {
	if fn == nil {
		return nil
	}
	return func(origin sourceaccess.CommitOrigin, candidate string) ([]rpc.VerifyWarning, error) {
		return fn(context.Background(), origin, candidate)
	}
}

func newAPILiveVerifyHook(fn liveVerifyFunc) api.ConfigVerifyHook {
	if fn == nil {
		return nil
	}
	return func(origin sourceaccess.CommitOrigin, _, candidate string) ([]rpc.VerifyWarning, error) {
		return fn(context.Background(), origin, candidate)
	}
}
