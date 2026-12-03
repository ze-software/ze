// VALIDATES: spec-release-build AC-8 — CheckReleaseGate refuses every
// unreleasable condition (invalid CalVer tag, non-empty output directory,
// dirty working tree, missing tag, unsigned/unverifiable tag, future-dated
// tag, and commit whose GitHub verify.yml workflow did not pass) with an
// operator error naming the tag, commit (where resolved), and fix command.
// PREVENTS: building a release from local uncommitted edits, an unsigned tag,
// a future date, an unverified commit, or overwriting an existing dist/<T>/.
package buildrelease

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	testGateTag    = "26.12.03"
	testGateCommit = "0123456789abcdef0123456789abcdef01234567"
	testGateShort  = "0123456789ab"
)

func passingGateDeps() GateDeps {
	fixedNow := time.Date(2026, 12, 3, 15, 0, 0, 0, time.UTC)
	fixedCommitTime := time.Date(2026, 12, 3, 14, 30, 0, 0, time.UTC)
	return GateDeps{
		Now: func() time.Time { return fixedNow },
		StatusClean: func(context.Context, string) (string, error) {
			return "", nil
		},
		TagExists: func(context.Context, string, string) (bool, error) {
			return true, nil
		},
		VerifyTag: func(context.Context, string, string) error {
			return nil
		},
		ResolveTag: func(context.Context, string, string) (string, time.Time, error) {
			return testGateCommit, fixedCommitTime, nil
		},
		VerifyCommit: func(context.Context, string, string) error {
			return nil
		},
	}
}

func TestBuildRefusesUnreleasableTag(t *testing.T) {
	ctx := t.Context()
	repo := t.TempDir()
	freshOut := filepath.Join(t.TempDir(), "dist", testGateTag)

	// Passing baseline proves the fixture itself succeeds when every gate holds.
	meta, err := CheckReleaseGate(ctx, repo, testGateTag, freshOut, passingGateDeps())
	if err != nil {
		t.Fatalf("CheckReleaseGate(passing) unexpected error: %v", err)
	}
	if meta.Tag != testGateTag {
		t.Errorf("meta.Tag = %q, want %q", meta.Tag, testGateTag)
	}
	if meta.Commit != testGateShort {
		t.Errorf("meta.Commit = %q, want %q", meta.Commit, testGateShort)
	}
	if meta.CommitFull != testGateCommit {
		t.Errorf("meta.CommitFull = %q, want %q", meta.CommitFull, testGateCommit)
	}

	nonEmptyOut := t.TempDir()
	if err := os.WriteFile(filepath.Join(nonEmptyOut, "old.tar.gz"), []byte("old"), 0o600); err != nil {
		t.Fatalf("seed non-empty output dir: %v", err)
	}

	cases := []struct {
		name      string
		tag       string
		outputDir string
		mutate    func(*GateDeps)
		wantParts []string
	}{
		{
			name:      "invalid CalVer tag",
			tag:       "v26.12.03",
			outputDir: freshOut,
			wantParts: []string{"v26.12.03", "YY.MM.DD", "fix: "},
		},
		{
			name:      "non-empty output directory",
			tag:       testGateTag,
			outputDir: nonEmptyOut,
			wantParts: []string{nonEmptyOut, "not empty", "fix: "},
		},
		{
			name:      "dirty working tree",
			tag:       testGateTag,
			outputDir: freshOut,
			mutate: func(d *GateDeps) {
				d.StatusClean = func(context.Context, string) (string, error) {
					return " M cmd/ze/main.go\n", nil
				}
			},
			wantParts: []string{testGateTag, "dirty", "git status", "fix: "},
		},
		{
			name:      "missing tag",
			tag:       testGateTag,
			outputDir: freshOut,
			mutate: func(d *GateDeps) {
				d.TagExists = func(context.Context, string, string) (bool, error) {
					return false, nil
				}
			},
			wantParts: []string{testGateTag, "does not exist", "git tag -s", "fix: "},
		},
		{
			name:      "unsigned or unverifiable tag",
			tag:       testGateTag,
			outputDir: freshOut,
			mutate: func(d *GateDeps) {
				d.VerifyTag = func(context.Context, string, string) error {
					return errors.New("error: no signature found")
				}
			},
			wantParts: []string{testGateTag, "GPG verification", "git tag -v " + testGateTag, "fix: "},
		},
		{
			name:      "tag dated after today UTC",
			tag:       "26.12.04",
			outputDir: freshOut,
			wantParts: []string{"26.12.04", "dated after today UTC", "2026-12-03", "fix: "},
		},
		{
			name:      "GitHub verify workflow did not succeed",
			tag:       testGateTag,
			outputDir: freshOut,
			mutate: func(d *GateDeps) {
				d.VerifyCommit = func(context.Context, string, string) error {
					return errors.New("no completed verify.yml run with conclusion success")
				}
			},
			wantParts: []string{testGateTag, testGateShort, verifyWorkflowFile, "gh run list --commit " + testGateCommit, "fix: "},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			deps := passingGateDeps()
			if tc.mutate != nil {
				tc.mutate(&deps)
			}
			_, err := CheckReleaseGate(ctx, repo, tc.tag, tc.outputDir, deps)
			if err == nil {
				t.Fatalf("CheckReleaseGate(%s) succeeded, want refusal", tc.name)
			}
			if _, ok := errors.AsType[*opererr.Error](err); !ok {
				t.Errorf("error is %T, want *opererr.Error", err)
			}
			rendered := err.Error()
			for _, part := range tc.wantParts {
				if !strings.Contains(rendered, part) {
					t.Errorf("refusal missing %q:\n%s", part, rendered)
				}
			}
		})
	}
}

func TestResolveTagMetadataSkipsMaintainerSigningAndGH(t *testing.T) {
	ctx := t.Context()
	deps := passingGateDeps()
	deps.StatusClean = func(context.Context, string) (string, error) {
		t.Fatal("ResolveTagMetadata must not check working-tree dirtiness")
		return "", nil
	}
	deps.VerifyTag = func(context.Context, string, string) error {
		t.Fatal("ResolveTagMetadata must not require maintainer GPG keyring")
		return nil
	}
	deps.VerifyCommit = func(context.Context, string, string) error {
		t.Fatal("ResolveTagMetadata must not require gh auth in CI rebuild")
		return nil
	}

	meta, err := ResolveTagMetadata(ctx, t.TempDir(), testGateTag, deps)
	if err != nil {
		t.Fatalf("ResolveTagMetadata: %v", err)
	}
	if meta.Commit != testGateShort {
		t.Errorf("Commit = %q, want %q", meta.Commit, testGateShort)
	}
}
