package vrfnet

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// VALIDATES: spec-vrf-3-linux-instances AC-16 -- with no device, Listen and Dial open
// ordinary sockets on every system. A device that is not there is an error that names
// it, and no socket is left open.
// PREVENTS: a service of a named instance that listens in the default one because its
// device is gone.
func TestListenAndDialNeedTheirDevice(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	listener, err := Listen(ctx, "", "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen in the default instance: %v", err)
	}
	defer func() { _ = listener.Close() }()
	conn, err := Dial(ctx, "", "tcp4", listener.Addr().String())
	if err != nil {
		t.Fatalf("dial in the default instance: %v", err)
	}
	if err := conn.Close(); err != nil {
		t.Errorf("close: %v", err)
	}

	// The second name is longer than a device name can be.
	for _, device := range []string{"ze-absent", "ze-a-name-of-more-than-15"} {
		opened, err := Listen(ctx, device, "tcp4", "127.0.0.1:0")
		if err == nil {
			_ = opened.Close()
			t.Errorf("listen on the absent device %s: no error", device)
		} else if !strings.Contains(err.Error(), device) {
			t.Errorf("listen error %q does not name %s", err, device)
		}
		dialed, err := Dial(ctx, device, "tcp4", listener.Addr().String())
		if err == nil {
			_ = dialed.Close()
			t.Errorf("dial from the absent device %s: no error", device)
		} else if !strings.Contains(err.Error(), device) {
			t.Errorf("dial error %q does not name %s", err, device)
		}
	}
}

// VALIDATES: OwnedAliasPrefix is the mark the interface component writes on the
// devices it owns.
// Method: read the declaration from the source, because core cannot import a component.
// PREVENTS: the two copies drifting apart, after which the default instance would count
// the addresses of every member as its own.
func TestOwnedAliasPrefixIsTheInterfaceComponents(t *testing.T) {
	path := filepath.Join("..", "..", "component", "iface", "device_owner.go")
	source, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := "const ownedDeviceAliasPrefix = " + strconv.Quote(OwnedAliasPrefix)
	if !strings.Contains(string(source), want) {
		t.Errorf("%s does not hold %q", path, want)
	}
}
