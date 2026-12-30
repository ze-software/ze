// Design: docs/functional-tests.md -- fixtures that read what the kernel holds
// Related: register_iface_await_device.go -- the registration

package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// awaitDevices returns once the kernel has every named network device at the same look, and
// names those that are missing when its share of the test budget is spent.
func awaitDevices(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("no device to wait for; usage: iface/await-device <device> [<device>]")
	}
	var missing []string
	found := Poll(ctx, WaitAttempts(50, 100*time.Millisecond, 300), 100*time.Millisecond, func() bool {
		missing = nil
		for _, device := range args {
			if _, err := commandOutput(ctx, "", nil, "", "ip", "link", "show", "dev", device); err != nil {
				missing = append(missing, device)
			}
		}
		return len(missing) == 0
	})
	if !found {
		return fmt.Errorf("the kernel has no device %s", strings.Join(missing, ", "))
	}
	_, err := fmt.Fprintln(os.Stdout, "OK: the kernel has "+strings.Join(args, " "))
	return err
}
