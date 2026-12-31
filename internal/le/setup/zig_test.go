package setup

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/zig"
)

// fakeZig is a store whose answers a test chooses.
type fakeZig struct {
	find, install error
	installs      int
}

func (f *fakeZig) Find(context.Context) (string, error) { return "/cache/zig", f.find }

func (f *fakeZig) Install(context.Context) error {
	f.installs++
	return f.install
}

// VALIDATES: setup reports an absent zig as skipped in each mode, also when its
// download fails, and downloads it only when the run may.
// PREVENTS: a developer whose setup fails for a compiler that building ze does
// not need, and a check or a `tools` run that downloads 55 MB.
func TestSetupWithoutZigSucceeds(t *testing.T) {
	absent := errors.New("zig is not installed")
	for _, tc := range []struct {
		name     string
		download bool
		find     error
		install  error
		want     State
		installs int
		says     string
	}{
		{name: "present", find: nil, want: StatePresent},
		{name: "present, and an install run", download: true, find: nil, want: StatePresent},
		{name: "absent, and no download allowed", find: absent, want: StateSkipped, says: zig.InstallCommand},
		{name: "absent, and installed", download: true, find: absent, want: StateInstalled, installs: 1},
		{name: "absent, and the download fails", download: true, find: absent, install: errors.New("the SHA-256 differs"),
			want: StateSkipped, installs: 1, says: "the SHA-256 differs"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeZig{find: tc.find, install: tc.install}
			report := &Report{}
			outcome := (&Setup{ZigDownload: tc.download, Zig: store}).visitZig(report)
			if outcome.State != tc.want {
				t.Errorf("the step answered %s, want %s", outcome.State, tc.want)
			}
			if outcome.State.Blocking() {
				t.Errorf("%s fails the run, and zig is optional", outcome.State)
			}
			if store.installs != tc.installs {
				t.Errorf("%d downloads, want %d", store.installs, tc.installs)
			}
			if !strings.Contains(report.Text(), tc.says) {
				t.Errorf("the report lacks %q:\n%s", tc.says, report.Text())
			}
		})
	}
}
