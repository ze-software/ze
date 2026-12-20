// Design: docs/architecture/container/runtime.md -- V-11 host privilege check for container configurations

package container

import (
	"errors"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestHostPrivilegeRefusesNonRootWithEnabledContainer validates V-11 (AC-15):
//   - non-root with an enabled container is refused by verifyContainerSections
//     and parseContainerSectionsWithPrivilege, naming the judged account (and
//     falling back to decimal UID when passwd lookup misses),
//   - non-root with only disabled containers or no container is accepted,
//   - root with an enabled container is accepted.
func TestHostPrivilegeRefusesNonRootWithEnabledContainer(t *testing.T) {
	savedEuid := currentEuid
	savedUser := currentUsername
	t.Cleanup(func() {
		currentEuid = savedEuid
		currentUsername = savedUser
	})

	enabledSections := containerSections(`{"container":{"instance":{"web":{"image":"probe"}}}}`)
	disabledSections := containerSections(`{"container":{"instance":{"web":{"image":"probe","enabled":false}}}}`)
	removedSections := containerSections(`{}`)
	absentSections := []sdk.ConfigSection{{Root: "interface", Data: `{}`}}

	// Non-root with named account and enabled container: refused.
	currentEuid = func() int { return 65534 }
	currentUsername = func(_ int) string { return "nobody" }
	err := verifyContainerSections(enabledSections)
	if err == nil {
		t.Fatal("verifyContainerSections accepted an enabled container as non-root")
	}
	opErr, isOper := errors.AsType[*opererr.Error](err)
	if !isOper {
		t.Fatalf("expected *opererr.Error, got %T: %v", err, err)
	}
	if !strings.Contains(opErr.Problem(), "nobody") {
		t.Errorf("refusal %q does not name judged user nobody", opErr.Problem())
	}
	if !strings.Contains(opErr.Problem(), "65534") {
		t.Errorf("refusal %q does not name judged uid 65534", opErr.Problem())
	}
	if opErr.Fix() == "" {
		t.Error("refusal has no fix command or guidance")
	}
	if _, _, parseErr := parseContainerSectionsWithPrivilege(enabledSections); parseErr == nil {
		t.Fatal("parseContainerSectionsWithPrivilege accepted an enabled container as non-root")
	}

	// Non-root with numeric UID fallback: refused naming the numeric UID.
	currentUsername = lookupCurrentUsername
	currentEuid = func() int { return 424242 }
	numErr := verifyContainerSections(enabledSections)
	if numErr == nil {
		t.Fatal("verifyContainerSections accepted an enabled container as uid 424242")
	}
	if !strings.Contains(numErr.Error(), "424242") {
		t.Errorf("refusal %q does not name judged numeric uid 424242", numErr.Error())
	}

	// Non-root permitted survivors: disabled-only, removed root, absent root.
	for name, sections := range map[string][]sdk.ConfigSection{
		"disabled only": disabledSections,
		"removed root":  removedSections,
		"absent root":   absentSections,
	} {
		if survivorErr := verifyContainerSections(sections); survivorErr != nil {
			t.Errorf("%s was refused as non-root: %v", name, survivorErr)
		}
	}

	// Root with enabled container: accepted.
	currentEuid = func() int { return 0 }
	if rootErr := verifyContainerSections(enabledSections); rootErr != nil {
		t.Errorf("enabled container was refused as root: %v", rootErr)
	}
}
