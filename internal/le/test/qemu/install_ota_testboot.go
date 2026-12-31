// Design: docs/architecture/testing/qemu-integration.md -- real appliance OTA.
// Related: install_ota.go -- the update proof this step belongs to.

package testqemu

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// otaTestbootRefusal is the part of the device's refusal that names its cause
// (targetSlotRefusal in third_party/gokrazy/patches/signed-update.patch).
const otaTestbootRefusal = "it runs a test boot"

// assertTestbootPushRefused signs updateImage again and pushes it to a guest
// that runs a testboot of it. updateImage MUST be the newest image of the
// appliance, because the push names none and so takes that one. The new
// signature passes the downgrade floor, so only the root slot the guest runs
// from can refuse the push. The guest MUST be rebooted before another update.
func (installer *Installer) assertTestbootPushRefused(ctx context.Context, image installISOImage, updateImage string) error {
	signed, err := installer.run(ctx, commandSpec{Name: image.Ze, Args: []string{zeApplianceArea, "sign", "image", InstallApplianceName, updateImage}, Dir: installer.Tree, Env: image.Env})
	if err != nil {
		return fmt.Errorf("sign the update image again: %w", err)
	}
	if signed.Code != 0 {
		return fmt.Errorf("sign the update image again: exit %d: %s", signed.Code, signed.Stderr)
	}
	pushed, err := installer.run(ctx, commandSpec{Name: image.Ze, Args: []string{zeApplianceArea, "push", InstallApplianceName}, Dir: installer.Tree, Env: image.Env})
	if err != nil {
		return fmt.Errorf("push during the test boot failed after %s: %w", otaPushProgress(pushed.Stderr), err)
	}
	if pushed.Code == 0 {
		return errors.New("the guest accepted a push during its test boot, over the root slot it runs from")
	}
	if !strings.Contains(pushed.Stderr, otaTestbootRefusal) {
		return fmt.Errorf("push during the test boot exited %d after %s, and not for the running root slot", pushed.Code, otaPushProgress(pushed.Stderr))
	}
	return nil
}
