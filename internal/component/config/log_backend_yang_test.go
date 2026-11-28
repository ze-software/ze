// Design: docs/architecture/config/environment-block.md -- environment/log/* is owned by slogutil.ApplyLogConfig
// Related: internal/core/slogutil/slogutil.go -- validBackends, the one Go declaration of the backends
//
// Goal: prove the backends an operator can write at environment/log/backend are
// backends slogutil writes to, so a word cannot exist on one side alone. The
// test sits here rather than beside validBackends because slogutil is under
// the model and MUST NOT import the loader (./le arch tier check); this package
// already imports both. Method: read the enumeration out of the loaded model
// with configyang.EnumValues, which fails on a leaf that declares no
// enumeration, and hold it to slogutil.BackendNames in both directions.

package config

import (
	"os"
	"slices"
	"strings"
	"testing"

	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/slogutil"

	// The blank import registers ze-hub-conf with the loader, which declares
	// the leaf read below.
	_ "github.com/ze-software/ze/internal/component/hub/yang"
)

const logBackendLeaf = "environment/log/backend"

// VALIDATES: the startup loader publishes the configured kmsg backend to
// slogutil, including when the caller supplied no log environment settings.
func TestStartupAppliesKmsgLogBackend(t *testing.T) {
	const key = "ze.log.backend"
	resetEnvCache(t)
	// An operator's environment wins over the file. Save every spelling
	// that env.Set could remove when the startup loader publishes the key.
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if env.Normalize(name) == env.Normalize(key) {
			t.Setenv(name, "")
		}
	}
	t.Setenv(key, "")
	_, err := LoadConfigForStart("environment { log { backend kmsg; } }", "test.conf", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := env.Get(key); got != "kmsg" {
		t.Errorf("startup set %s to %q, want kmsg", key, got)
	}
}

// TestLogBackendLeafMatchesSlogutil holds the leaf to slogutil's backend set.
func TestLogBackendLeafMatchesSlogutil(t *testing.T) {
	model, err := configyang.EnumValues(logBackendLeaf)
	if err != nil {
		t.Fatalf("read the enumeration at %s: %v", logBackendLeaf, err)
	}

	written := slogutil.BackendNames()
	if !slices.Equal(model, written) {
		t.Errorf("the model at %s offers %v and slogutil accepts %v", logBackendLeaf, model, written)
	}
}

const logSyslogFacilityLeaf = "environment/log/syslog/facility"

// TestLogSyslogFacilityLeafMatchesSlogutil holds the facility leaf to
// slogutil's facility set in both directions, the same way the test above
// holds the backend leaf: a word only the model offers is refused by
// ApplyLogConfig, and a word only Go accepts is one no config file can write.
func TestLogSyslogFacilityLeafMatchesSlogutil(t *testing.T) {
	model, err := configyang.EnumValues(logSyslogFacilityLeaf)
	if err != nil {
		t.Fatalf("read the enumeration at %s: %v", logSyslogFacilityLeaf, err)
	}
	model = slices.Sorted(slices.Values(model))

	accepted := slogutil.FacilityNames()
	if !slices.Equal(model, accepted) {
		t.Errorf("the syslog facilities disagree: the model at %s holds %v and slogutil accepts %v",
			logSyslogFacilityLeaf, model, accepted)
	}
}
