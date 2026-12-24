// Design: docs/architecture/testing/interop.md -- FreeRADIUS admin login with source-address auto
// Related: radius.go -- registers radius-login-source-auto
// Related: docs/guide/radius.md -- auto sends NAS-Identifier without NAS-IP-Address

package radius

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
)

// checkLoginSourceAuto proves spec-outbound-source-address-explicit AC-3 and
// Section 6 against FreeRADIUS: with source-address auto, Ze sends
// NAS-Identifier alone (no NAS-IP-Address) and FreeRADIUS accepts the login.
func checkLoginSourceAuto(ctx context.Context, lab *scenarioLab) error {
	if err := lab.assertLocalControl(ctx, papShape); err != nil {
		return err
	}
	result, err := lab.login(ctx, radiusUser, papPassword, allowedCommand)
	if err != nil {
		return fmt.Errorf("assertion 2: %w", err)
	}
	if result.ExitCode != 0 {
		return fmt.Errorf("assertion 2: %s could not run %q with source-address auto (exit %d): %s",
			radiusUser, allowedCommand, result.ExitCode, result.Output)
	}
	if err := lab.assertAuthSource(ctx, radiusUser, sourceRADIUS); err != nil {
		return fmt.Errorf("assertion 2: %w", err)
	}
	want := wantRecord(verdictAccept, radiusUser, papShape)
	_, _, err = interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     lab.timeout,
		Interval:    time.Second,
		Description: "FreeRADIUS record with NAS-Identifier and no NAS-IP-Address",
	}, func(probeCtx context.Context) (string, error) {
		return lab.lab.Query(probeCtx, serverPeer, []string{catCommand, serverLogPath}, nil)
	}, func(text string) bool {
		for line := range strings.SplitSeq(text, "\n") {
			rec, ok := parseServerRecord(line)
			if ok && want.matches(rec) && rec.NASIPAddress == "none" {
				return true
			}
		}
		return false
	})
	if err != nil {
		return fmt.Errorf("assertion 3: %w", err)
	}
	return nil
}
