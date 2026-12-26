//go:build linux

// Related: resolv_decoy_linux.go -- Linux mount-namespace /etc/resolv.conf decoy

package fixture

import (
	"context"
	"errors"
	"net"
	"os"
	"slices"
	"strings"
	"testing"
)

// VALIDATES: inside an unprivileged Linux user+net+mount namespace,
// StartResolvDecoy bind-mounts /etc/resolv.conf onto 127.0.0.53:53, an
// unguarded Go resolver lookup hits the decoy and returns DefaultResolvDecoyIP,
// and AssertDecoySilent catches the leak with the queried name.
// PREVENTS: a broken bind-mount leaving /etc/resolv.conf untouched so decoy
// tests pass silently without trapping Go's resolver.
func TestResolvDecoyMountNamespace(t *testing.T) {
	if !EnterResolvDecoyUserns(t) {
		return
	}

	decoy, err := StartResolvDecoy(ResolvDecoyOptions{
		MountResolvConf: true,
		ResolvConfExtra: "# decoy-marker-test",
	})
	if err != nil {
		t.Fatalf("StartResolvDecoy(MountResolvConf): %v", err)
	}
	defer func() {
		if closeErr := decoy.Close(); closeErr != nil {
			t.Errorf("decoy.Close: %v", closeErr)
		}
	}()

	raw, err := os.ReadFile("/etc/resolv.conf")
	if err != nil {
		t.Fatalf("read /etc/resolv.conf: %v", err)
	}
	if !strings.Contains(string(raw), "nameserver 127.0.0.53") {
		t.Fatalf("/etc/resolv.conf lacks decoy nameserver:\n%s", string(raw))
	}
	if !strings.Contains(string(raw), "# decoy-marker-test") {
		t.Fatalf("/etc/resolv.conf lacks extra marker:\n%s", string(raw))
	}

	// Prove an unguarded Go pure-Go resolver reads the bind-mounted file and
	// hits our decoy UDP listener on 127.0.0.53:53.
	r := &net.Resolver{PreferGo: true}
	addrs, err := r.LookupHost(context.Background(), "trapped.example.test")
	if err != nil {
		t.Fatalf("unguarded LookupHost through decoy: %v", err)
	}
	if !slices.Contains(addrs, DefaultResolvDecoyIP.String()) {
		t.Fatalf("unguarded LookupHost returned %v, want %s", addrs, DefaultResolvDecoyIP)
	}

	silenceErr := decoy.AssertDecoySilent()
	if !errors.Is(silenceErr, ErrResolvDecoyReceivedQueries) {
		t.Fatalf("AssertDecoySilent = %v, want ErrResolvDecoyReceivedQueries", silenceErr)
	}
	if !strings.Contains(silenceErr.Error(), "trapped.example.test.") {
		t.Errorf("AssertDecoySilent = %q, want trapped.example.test.", silenceErr.Error())
	}
}
