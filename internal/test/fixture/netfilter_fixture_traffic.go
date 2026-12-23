// Design: docs/architecture/traffic/cos-plugin.md -- traffic control qdisc reload functional fixtures

package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"syscall"
	"time"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func sleepFixture(duration time.Duration) Driver {
	return func(ctx context.Context, _ []string) error {
		if !sleepContext(ctx, duration) {
			return ctx.Err()
		}
		return nil
	}
}

// trafficRollbackFailerName sorts after "traffic". Sections apply in the order
// of the participant names, so traffic control has programmed the kernel when
// this participant refuses.
const trafficRollbackFailerName = "zz-traffic-rollback-failer"

// runTrafficRollbackFailer refuses every section apply, which makes the engine
// roll the transaction back.
func runTrafficRollbackFailer(ctx context.Context) error {
	declaration := &sdk.Registration{WantsConfig: []string{"traffic"}}
	if declared, err := answerQuery(declaration); declared {
		return err
	}
	plugin, err := newObserver(trafficRollbackFailerName)
	if err != nil {
		return fmt.Errorf("connect traffic rollback failer: %w", err)
	}
	defer plugin.Close() //nolint:errcheck // Run returns the useful transport error
	plugin.OnConfigApply(func(_ []sdk.ConfigDiffSection) error {
		return errors.New("traffic rollback: refusing the section apply on purpose")
	})
	return plugin.Run(ctx, declaration)
}

func trafficReloadQdisc(ctx context.Context, _ []string) error {
	pid, err := waitDaemon(ctx, 200)
	if err != nil {
		return err
	}
	if !sleepContext(ctx, 500*time.Millisecond) {
		return ctx.Err()
	}
	// A failed show MUST stop the fixture: an empty tc-after.txt would satisfy
	// the .ci's not-contains=htb with no kernel state read.
	before, err := netfilterCommandOutput(ctx, "tc", "qdisc", "show", "dev", "eth0")
	if err != nil {
		return fmt.Errorf("tc qdisc show dev eth0 before reload: %w", err)
	}
	if err := os.WriteFile("tc-before.txt", []byte(before), 0o600); err != nil {
		return err
	}
	if err := stageReloadConfig(); err != nil {
		return err
	}
	if err := signalProcess(pid, syscall.SIGHUP); err != nil {
		return err
	}
	if !sleepContext(ctx, 2*time.Second) {
		return ctx.Err()
	}
	after, err := netfilterCommandOutput(ctx, "tc", "qdisc", "show", "dev", "eth0")
	if err != nil {
		return fmt.Errorf("tc qdisc show dev eth0 after reload: %w", err)
	}
	if err := os.WriteFile("tc-after.txt", []byte(after), 0o600); err != nil {
		return err
	}
	return signalProcess(pid, syscall.SIGTERM)
}
