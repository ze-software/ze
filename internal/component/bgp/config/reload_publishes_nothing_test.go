// Design: docs/architecture/config/environment-block.md -- the BGP loaders of a reload publish nothing

package bgpconfig

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/slogutil"

	// The candidate holds `system { log { ... } }`, which this module declares.
	_ "github.com/ze-software/ze/internal/component/config/system/yang"
)

const publishingCandidate = `system {
	log {
		level debug;
		stdout { enabled true; }
	}
}
environment { bgp { openwait 61; } }
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000; } }
}
`

// VALIDATES: neither loader BGP runs over the candidate of a reload changes the
// log levels, the log outputs or the environment of the process, and the
// operator's ze.<config-path> overrides still reach the BGP settings.
// PREVENTS: a commit that is only being verified, or is refused afterwards,
// replacing the log outputs of a running router.
func TestReloadLoadersPublishNothing(t *testing.T) {
	t.Cleanup(env.ResetCache)
	for _, key := range []string{"ze.log", "ze.log.relay", "ze.log.syslog.facility", "ze.bgp.openwait"} {
		t.Setenv(key, "")
	}
	t.Setenv("ze.bgp.router-id", "10.0.0.9")
	env.ResetCache()
	slogutil.ResetSystemLogConfig()
	t.Cleanup(slogutil.ResetSystemLogConfig)

	path := filepath.Join(t.TempDir(), "router.conf")
	if err := os.WriteFile(path, []byte(publishingCandidate), 0o600); err != nil {
		t.Fatal(err)
	}
	store := newReloadFileStore(t, path)

	checkUnchanged := func(loader string) {
		t.Helper()
		if got := env.Get("ze.log"); got != "" {
			t.Errorf("%s published the log level %q", loader, got)
		}
		if slogutil.ActiveSystemLogConfig().Stdout.Enabled {
			t.Errorf("%s put the log outputs of the candidate in force", loader)
		}
		if got := env.Get("ze.bgp.openwait"); got != "" {
			t.Errorf("%s published the environment setting openwait %q", loader, got)
		}
	}

	// The candidate holds no such instance, so this loader answers no peers. It
	// loads the whole candidate to find that out.
	_, _, _, _, err := createInstanceFileReloadFunc(store, nil, aCandidate)("red", path)
	if err != nil {
		t.Fatalf("load the candidate for a network instance: %v", err)
	}
	checkUnchanged("the loader of a network instance")

	_, globals, _, err := createReloadFunc(store, nil, aCandidate)(path)
	if err != nil {
		t.Fatalf("load the candidate: %v", err)
	}
	checkUnchanged("the loader of the default instance")
	if globals.RouterID != 0x0A000009 {
		t.Errorf("router-id = %#x, want the operator's override 0x0a000009", globals.RouterID)
	}
}
