// Design: docs/architecture/config/environment.md -- system/log/* is owned by slogutil.ApplySystemLogConfig
// Related: internal/core/slogutil/syslog.go -- FacilityNames, the one Go declaration of syslog facilities
//
// Goal: prove the startup loader publishes system/log/kmsg/enabled to slogutil
// and that every syslog facility enumeration leaf under system/log/syslog
// agrees with slogutil.FacilityNames in both directions. The test sits here
// rather than beside slogutil because slogutil is under the model and MUST NOT
// import the loader (./le arch tier check); this package already imports both.

package config

import (
	"os"
	"slices"
	"strings"
	"testing"

	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/slogutil"

	// The blank import registers ze-system-conf with the loader, which declares
	// the leaves read below.
	_ "github.com/ze-software/ze/internal/component/config/system/yang"
)

// VALIDATES: the startup loader publishes system { log { kmsg { enabled true; } } }
// to slogutil, including when the caller supplied no log environment settings.
func TestStartupAppliesKmsgLogBackend(t *testing.T) {
	const key = "ze.system.log.kmsg.enabled"
	resetEnvCache(t)
	// An operator's environment wins over the file. Clear every inherited
	// spelling so the startup loader's config value is what takes effect.
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if env.Normalize(name) == env.Normalize(key) {
			t.Setenv(name, "")
			if err := os.Unsetenv(name); err != nil {
				t.Fatalf("unset %s: %v", name, err)
			}
		}
	}
	for _, logKey := range []string{"ze.log", "ze.log.relay", "ze.log.syslog.facility"} {
		t.Setenv(logKey, "")
		if err := os.Unsetenv(logKey); err != nil {
			t.Fatalf("unset %s: %v", logKey, err)
		}
	}
	env.ResetCache()
	t.Cleanup(slogutil.ResetSystemLogConfig)

	_, err := LoadConfigForStart("system { log { kmsg { enabled true; } } }", "test.conf", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !slogutil.ActiveSystemLogConfig().Kmsg.Enabled {
		t.Error("startup left slogutil.ActiveSystemLogConfig().Kmsg.Enabled false, want true")
	}
}

// TestLogSyslogFacilityLeafMatchesSlogutil holds both syslog facility leaves
// under system/log/syslog to slogutil's facility set in both directions: a word
// only the model offers is refused by ApplySystemLogConfig, and a word only Go
// accepts is one no config file can write.
func TestLogSyslogFacilityLeafMatchesSlogutil(t *testing.T) {
	accepted := slogutil.FacilityNames()
	for _, leaf := range []string{
		"system/log/syslog/facility",
		"system/log/syslog/host/facility",
	} {
		t.Run(leaf, func(t *testing.T) {
			model, err := configyang.EnumValues(leaf)
			if err != nil {
				t.Fatalf("read the enumeration at %s: %v", leaf, err)
			}
			model = slices.Sorted(slices.Values(model))
			if !slices.Equal(model, accepted) {
				t.Errorf("the syslog facilities disagree: the model at %s holds %v and slogutil accepts %v",
					leaf, model, accepted)
			}
		})
	}
}
