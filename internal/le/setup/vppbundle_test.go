package setup

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/appliance"
)

// VALIDATES: setup reports the VPP bundle in both modes, downloads a matching
// ready-built one on an install run only, and otherwise names the compile
// command. No answer fails the run, because VPP is optional.
// PREVENTS: setup compiling VPP for an hour unasked, a check run that
// downloads, and a missing optional bundle turning a check red.
func TestVPPBundleStep(t *testing.T) {
	missing := errors.New("not in the cache")
	for _, tc := range []struct {
		name      string
		goos      string
		check     bool
		cached    error
		pin       error
		download  error
		want      State
		downloads int
		says      []string
		neverSays string
	}{
		{name: "macOS", goos: osDarwin, cached: missing, pin: appliance.ErrVPPPinAbsent, want: StateSkipped},
		{name: "cached", goos: osLinux, want: StatePresent},
		{name: "check, no pin", goos: osLinux, check: true, cached: missing, pin: appliance.ErrVPPPinAbsent,
			want: StateSkipped, says: []string{"./le build vpp bundle", "over an hour"}, neverSays: vppInstallCommand},
		{name: "check, pin matches", goos: osLinux, check: true, cached: missing,
			want: StateSkipped, says: []string{vppInstallCommand}, neverSays: "./le build vpp bundle"},
		{name: "install, no pin", goos: osLinux, cached: missing, pin: appliance.ErrVPPPinAbsent,
			want: StateSkipped, says: []string{"./le build vpp bundle", appliance.VPPBundlePinRel}},
		{name: "install, stale pin", goos: osLinux, cached: missing, pin: appliance.ErrVPPPinStale,
			want: StateSkipped, says: []string{"./le build vpp bundle", "other VPP sources"}},
		{name: "install, pin matches", goos: osLinux, cached: missing,
			want: StateInstalled, downloads: 1, says: []string{zeRebuildCommand}, neverSays: "./le build vpp bundle"},
		{name: "install, download fails", goos: osLinux, cached: missing, download: errors.New("SHA-256 differs"),
			want: StateSkipped, downloads: 1, says: []string{"SHA-256 differs", vppInstallCommand}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			downloads := 0
			s := &Setup{
				GOOS:      tc.goos,
				Check:     tc.check,
				VPPCached: func() error { return tc.cached },
				VPPPinned: func() (func(context.Context) error, error) {
					if tc.pin != nil {
						return nil, tc.pin
					}
					return func(context.Context) error {
						downloads++
						return tc.download
					}, nil
				},
			}
			report := &Report{}
			outcome := s.visitVPPBundle(report)
			if outcome.State != tc.want {
				t.Errorf("the step answered %s, want %s", outcome.State, tc.want)
			}
			if outcome.State.Blocking() {
				t.Errorf("%s fails the run, and VPP is optional", outcome.State)
			}
			if downloads != tc.downloads {
				t.Errorf("%d downloads, want %d", downloads, tc.downloads)
			}
			text := report.Text()
			for _, want := range tc.says {
				if !strings.Contains(text, want) {
					t.Errorf("the report lacks %q:\n%s", want, text)
				}
			}
			if tc.neverSays != "" && strings.Contains(text, tc.neverSays) {
				t.Errorf("the report names %q:\n%s", tc.neverSays, text)
			}
		})
	}
}
