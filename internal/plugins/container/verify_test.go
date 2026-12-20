// Design: docs/architecture/container/runtime.md -- unified offline and online verifier tests (Table V-1)

package container_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/plugins/container"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const testRoot = "container"

func verifySections(containerJSON string) []sdk.ConfigSection {
	return []sdk.ConfigSection{
		{Root: testRoot, Data: containerJSON},
		{Root: "interface", Data: `{"interface":{"backend":"kernel"}}`},
		{Root: "firewall", Data: `{"firewall":{"backend":"kernel"}}`},
	}
}

func requireVerifier(t *testing.T) func([]sdk.ConfigSection) error {
	t.Helper()
	reg := registry.Lookup(container.PluginName)
	if reg == nil {
		t.Fatal("container plugin not registered")
	}
	if reg.InProcessConfigVerifier == nil {
		t.Fatal("container plugin has no InProcessConfigVerifier")
	}
	return reg.InProcessConfigVerifier
}

func requireOperRefusal(t *testing.T, err error) *opererr.Error {
	t.Helper()
	if err == nil {
		t.Fatal("expected refusal, got nil")
	}
	opErr, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("expected *opererr.Error, got %T: %v", err, err)
	}
	if opErr.Fix() == "" {
		t.Errorf("refusal %q carries no fix", opErr.Problem())
	}
	return opErr
}

// TestVerifierAndConfigureCallOneJudge proves the in-process verifier and the
// plugin's ConfigTx configure/verify path agree on every delivery.
func TestVerifierAndConfigureCallOneJudge(t *testing.T) {
	cleanup := container.WithHostProbeForTest(4, 0, "root")
	t.Cleanup(cleanup)
	verify := requireVerifier(t)

	for _, tc := range []struct {
		name    string
		data    string
		refused bool
	}{
		{"isolated container", `{"container":{"instance":{"solo":{"image":"redis"}}}}`, false},
		{"v3 memory mounts", `{"container":{"instance":{"web":{"image":"redis","memory":128,"shared-memory":129}}}}`, true},
		{"v10 capability conflict", `{"container":{"instance":{"web":{"image":"redis","capability":["chown"],"capability-drop":["chown"]}}}}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sections := verifySections(tc.data)
			staticErr := verify(sections)
			reloadErr := container.NewConfigTxForTest().Verify(sections)
			bootErr := container.NewConfigTxForTest().Configure(sections)

			if (staticErr != nil) != tc.refused {
				t.Fatalf("static verifier = %v, want refused=%v", staticErr, tc.refused)
			}
			staticText, reloadText, bootText := "", "", ""
			if staticErr != nil {
				staticText = staticErr.Error()
			}
			if reloadErr != nil {
				reloadText = reloadErr.Error()
			}
			if bootErr != nil {
				bootText = bootErr.Error()
			}
			if reloadText != staticText {
				t.Errorf("reload verify %q != static verifier %q", reloadText, staticText)
			}
			if bootText != staticText {
				t.Errorf("boot configure %q != static verifier %q", bootText, staticText)
			}
		})
	}
}

func TestVerifyRefusesMemoryMountsAboveMemory(t *testing.T) {
	cleanup := container.WithHostProbeForTest(4, 0, "root")
	t.Cleanup(cleanup)
	verify := requireVerifier(t)
	err := verify(verifySections(`{"container":{"instance":{"web":{"image":"redis","memory":128,"shared-memory":64,"tmpfs":{"t":{"destination":"/tmp","size":65}}}}}}`))
	opErr := requireOperRefusal(t, err)
	if !strings.Contains(opErr.Problem(), "129 mebibytes") {
		t.Errorf("V-3 problem = %q", opErr.Problem())
	}
}

func TestVerifyRefusesOnePathTwice(t *testing.T) {
	cleanup := container.WithHostProbeForTest(4, 0, "root")
	t.Cleanup(cleanup)
	verify := requireVerifier(t)
	err := verify(verifySections(`{"container":{"instance":{"web":{"image":"redis","volume":{"v":{"destination":"/data"}},"tmpfs":{"t":{"destination":"/data","size":8}}}}}}`))
	opErr := requireOperRefusal(t, err)
	if !strings.Contains(opErr.Problem(), "/data") {
		t.Errorf("V-7 problem = %q", opErr.Problem())
	}
}

func TestVerifyRefusesCapabilityAddedAndDropped(t *testing.T) {
	cleanup := container.WithHostProbeForTest(4, 0, "root")
	t.Cleanup(cleanup)
	verify := requireVerifier(t)
	err := verify(verifySections(`{"container":{"instance":{"web":{"image":"redis","capability":["chown"],"capability-drop":["chown"]}}}}`))
	opErr := requireOperRefusal(t, err)
	if !strings.Contains(opErr.Problem(), "chown") {
		t.Errorf("V-10 problem = %q", opErr.Problem())
	}
}

func TestVerifyAcceptsIsolatedContainer(t *testing.T) {
	cleanup := container.WithHostProbeForTest(4, 0, "root")
	t.Cleanup(cleanup)
	verify := requireVerifier(t)
	if err := verify(verifySections(`{"container":{"instance":{"solo":{"image":"redis"}}}}`)); err != nil {
		t.Fatalf("isolated container refused: %v", err)
	}
}

func TestHostRefusalMessagesNameTheFix(t *testing.T) {
	cleanup := container.WithHostProbeForTest(4, 1000, "operator")
	t.Cleanup(cleanup)
	verify := requireVerifier(t)
	err := verify(verifySections(`{"container":{"instance":{"web":{"image":"redis"}}}}`))
	opErr := requireOperRefusal(t, err)
	if !strings.Contains(opErr.Problem(), "operator") {
		t.Errorf("V-11 problem = %q, missing judged username", opErr.Problem())
	}
	if opErr.Why() == "" {
		t.Error("V-11 refusal missing why")
	}
	if opErr.Fix() == "" {
		t.Error("V-11 refusal missing fix")
	}
}
