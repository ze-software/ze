//go:build linux

// Design: docs/functional-tests.md -- isolated route-policy command authority.

package fixture

import (
	"testing"

	"golang.org/x/sys/unix"
)

func TestImportCommandRetainsOnlyNetworkAdministration(t *testing.T) {
	attributes, err := importCommandAttributes()
	if err != nil {
		t.Fatal(err)
	}
	if len(attributes.AmbientCaps) != 1 {
		t.Fatalf("route-policy ip command ambient grant %v, want only CAP_NET_ADMIN", attributes.AmbientCaps)
	}
	if attributes.AmbientCaps[0] != unix.CAP_NET_ADMIN {
		t.Errorf("route-policy ip command ambient capability %d, want CAP_NET_ADMIN", attributes.AmbientCaps[0])
	}
	if attributes.Credential != nil {
		t.Error("route-policy ip command changed the observer's identity")
	}
}

func TestNetfilterCommandAuthority(t *testing.T) {
	for _, tc := range []struct {
		name, namespace string
		grant           bool
	}{
		{"ip", "", false},
		{"nft", "", false},
		{"ze", "1", false},
		{"ip", "1", true},
		{"nft", "1", true},
	} {
		t.Setenv("ZE_TEST_NETNS", tc.namespace)
		cmd, err := netfilterCommand(t.Context(), tc.name, "list")
		if err != nil {
			t.Fatal(err)
		}
		attr := cmd.SysProcAttr
		if !tc.grant {
			if attr != nil {
				t.Errorf("%s namespace %q: unexpected credentials %+v", tc.name, tc.namespace, attr)
			}
			continue
		}
		if attr == nil || attr.Credential != nil || len(attr.AmbientCaps) != 1 || attr.AmbientCaps[0] != unix.CAP_NET_ADMIN {
			t.Errorf("%s: expected only CAP_NET_ADMIN with unchanged identity, got %+v", tc.name, attr)
		}
	}
}
