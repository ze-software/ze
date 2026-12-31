// Design: docs/architecture/testing/qemu-integration.md -- real appliance OTA.

package testqemu

import (
	"context"
	"strings"
	"testing"
)

// VALIDATES: the update proof signs the image again, pushes it while the guest
// runs its test boot, and fails unless the guest refuses that push for the root
// slot it runs from.
// PREVENTS: a proof that passes a device whose second push overwrites the
// running root filesystem.
func TestApplianceOTARefusesPushDuringTestboot(t *testing.T) {
	for _, tc := range []struct {
		name   string
		answer commandResult
		want   string
	}{
		{name: "refused for the running slot", answer: commandResult{Code: 1, Stderr: "error: " + otaTestbootRefusal}},
		{name: "accepted", want: "accepted a push during its test boot"},
		{name: "refused for another reason", answer: commandResult{Code: 1, Stderr: "error: issued time is not newer"}, want: "not for the running root slot"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := newOTAProtocolFixture(t, false)
			original := fixture.installer.ops.Run
			var signs, pushes int
			fixture.installer.ops.Run = func(ctx context.Context, spec commandSpec) (commandResult, error) {
				if len(spec.Args) > 1 {
					switch spec.Args[1] {
					case "sign":
						signs++
					case "push":
						pushes++
						if pushes == 2 {
							if signs != 1 {
								t.Errorf("the second push followed %d signatures, want 1", signs)
							}
							return tc.answer, nil
						}
					}
				}
				return original(ctx, spec)
			}
			report, err := fixture.installer.executeApplianceOTA(t.Context())
			if pushes != 2 {
				t.Fatalf("the proof pushed %d times, want 2: %v", pushes, err)
			}
			if tc.want == "" {
				if err != nil {
					t.Fatalf("the proof failed on a refused push: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("the proof passed: %+v", report)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("failure %q does not hold %q", err, tc.want)
			}
		})
	}
}
