// Design: docs/guide/developer-setup.md -- the one version of zig, and who needs it
// Related: setup.go -- Run visits this step after the VPP bundle.
//
// zig compiles the memory library, and nothing else in the tree. ze embeds that
// library ready built, so only a person who changes it needs zig, and no answer
// of this step fails a run.

package setup

import (
	"context"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/zig"
)

const zigName = "zig"

// zigStore finds the pinned zig and installs it (zig.Store).
type zigStore interface {
	// Find answers the path of the pinned zig, and downloads nothing.
	Find(ctx context.Context) (string, error)
	// Install downloads it, checks its SHA-256 and keeps it in the Ze cache.
	Install(ctx context.Context) error
}

// zigStore answers the store of this run.
func (s *Setup) zigStore() (zigStore, error) {
	if s.Zig != nil {
		return s.Zig, nil
	}
	return zig.Host()
}

// visitZig reports whether the pinned zig is here, and downloads it when the run
// may. It answers PRESENT, INSTALLED or SKIPPED, because zig is optional.
func (s *Setup) visitZig(report *Report) Outcome {
	skipped := Outcome{Name: zigName, State: StateSkipped, Detail: "optional, and not installed"}

	store, err := s.zigStore()
	if err != nil {
		noteZigFailure(report, err)
		return skipped
	}
	ctx := context.Background()
	if path, err := store.Find(ctx); err == nil {
		return Outcome{Name: zigName, State: StatePresent, Detail: path}
	}
	report.Note("  zig: only `./le build memory-library` needs zig " + zig.Version + ", and it is not installed. Building ze does not need it.")
	if !s.ZigDownload {
		report.Note("    To download it, run:")
		report.Note("    " + zig.InstallCommand)
		return skipped
	}
	report.Note("    Downloading it from ziglang.org into the Ze cache.")
	if err := store.Install(ctx); err != nil {
		noteZigFailure(report, err)
		skipped.Detail = "optional, and the download failed"
		return skipped
	}
	return Outcome{Name: zigName, State: StateInstalled}
}

// noteZigFailure says why there is no zig, and what to run once that is corrected.
func noteZigFailure(report *Report, err error) {
	var why textbuf.Buffer
	report.Note(why.Str("    zig was not installed: ").Err(err).String())
	report.Note("    Correct what it reports, then run:")
	report.Note("    " + zig.InstallCommand)
}
