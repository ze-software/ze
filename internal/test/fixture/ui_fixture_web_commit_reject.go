// Design: docs/architecture/web-interface.md -- web UI commit rejection functional fixture

package fixture

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func init() {
	Register("ui/web-commit-reject", uiDriver(runWebCommitReject))
}

func runWebCommitReject(ctx context.Context) error {
	declaration := &sdk.Registration{WantsConfig: []string{namespaceBGP}}
	if declared, err := answerQuery(mergeObserverSends(declaration)); declared {
		return err
	}
	plugin, err := newObserver("web-commit-reject")
	if err != nil {
		return fmt.Errorf("connect web reject plugin: %w", err)
	}
	defer plugin.Close() //nolint:errcheck // Run returns the useful transport error

	waitCtx, cancelWait := context.WithCancel(ctx)
	defer cancelWait()

	var waitOnce sync.Once
	var waitWG sync.WaitGroup
	waitErr := make(chan error, 1)
	// Wait for peer1's initial End-of-RIB once at boot outside OnAllPluginsReady
	// so peers start first, and never inside OnConfigApply: during a web commit
	// reload the server refuses peer inspection while candidate bus grants are
	// unsettled, which would deadlock OnConfigApply until the HTTP call timed out.
	plugin.OnAllPluginsReady(func() error {
		waitOnce.Do(func() {
			waitWG.Go(func() {
				waitErr <- p12WaitPeersEOR(waitCtx, plugin, "peer1")
			})
		})
		return nil
	})
	plugin.OnConfigApply(func([]sdk.ConfigDiffSection) error {
		return errors.New("web test apply rejected")
	})

	// runObserver declares the observer's cli sends: the End-of-RIB wait above
	// reads `show bgp | limit peer <sel> | extensive`, and an undeclared send
	// is refused at the bus.
	runErr := runObserver(ctx, plugin, declaration)
	var eorErr error
	select {
	case eorErr = <-waitErr:
	default:
	}
	cancelWait()
	waitWG.Wait()
	if eorErr != nil {
		return errors.Join(eorErr, runErr)
	}
	return runErr
}
