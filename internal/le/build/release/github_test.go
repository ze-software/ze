// VALIDATES: spec-release-build AC-26 (draft creation, asset upload,
// re-runnable draft replacement, refusal on already-published release), AC-28
// (publish on full CI hash match + Homebrew tap Contents API update), AC-29
// (publish refuses any mismatch and leaves draft as draft), AC-30 (publish on
// already-published matching release skips publishing and retries tap push
// only), R-7 (incomplete draft asset set refused), and R-10 (unauthenticated
// gh refused before work).
// PREVENTS: publishing mismatched or partial release artifacts, mutating an
// immutable published release, or failing to recover from a tap push error.
package buildrelease

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
)

const testPublishCommit = "0123456789abcdef0123456789abcdef01234567"

type fakeGitHubClient struct {
	authErr      error
	state        ReleaseState
	ciHashList   HashList
	ciErr        error
	tapErr       error
	createCalls  int
	uploadCalls  int
	publishCalls int
	tapCalls     int
	lastNotes    string
	lastTapRepo  string
	lastTapPath  string
	lastTapBody  string
}

func (f *fakeGitHubClient) CheckAuth(_ context.Context) error {
	return f.authErr
}

func (f *fakeGitHubClient) ViewRelease(_ context.Context, _, _ string) (ReleaseState, error) {
	status := f.state.Status
	if status == "" {
		status = ReleaseStatusAbsent
	}
	return ReleaseState{
		Status: status,
		Assets: slices.Clone(f.state.Assets),
	}, nil
}

func (f *fakeGitHubClient) CreateDraftRelease(_ context.Context, _, _, notesFile string) error {
	f.createCalls++
	f.lastNotes = notesFile
	f.state.Status = ReleaseStatusDraft
	return nil
}

func (f *fakeGitHubClient) UploadReleaseAssets(_ context.Context, _, _ string, files []string) error {
	f.uploadCalls++
	names := make([]string, 0, len(files))
	for _, p := range files {
		names = append(names, filepath.Base(p))
	}
	slices.Sort(names)
	f.state.Assets = names
	return nil
}

func (f *fakeGitHubClient) PublishRelease(_ context.Context, _, _ string) error {
	f.publishCalls++
	f.state.Status = ReleaseStatusPublished
	return nil
}

func (f *fakeGitHubClient) DownloadRebuildHashList(_ context.Context, _, _, _ string) (HashList, error) {
	if f.ciErr != nil {
		return HashList{}, f.ciErr
	}
	return f.ciHashList, nil
}

func (f *fakeGitHubClient) UpdateTapFormula(_ context.Context, tapRepo, formulaPath, _ string, content []byte) error {
	f.tapCalls++
	f.lastTapRepo = tapRepo
	f.lastTapPath = formulaPath
	f.lastTapBody = string(content)
	return f.tapErr
}

func populateBuiltReleaseFixture(t *testing.T) (dir string, expectedHashes HashList, allAssets []string) {
	t.Helper()
	dir = t.TempDir()

	files := map[string]string{
		"ze_" + testBuildTag + "_linux_amd64.tar.gz":  "linux-amd64-archive",
		"ze_" + testBuildTag + "_darwin_arm64.tar.gz": "darwin-arm64-archive",
		FormulaFile:   "class Ze < Formula\nend\n",
		ChangelogFile: "# Ze " + testBuildTag + "\n\nFirst release of Ze.\n",
	}
	names := make([]string, 0, len(files))
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		names = append(names, name)
	}

	checksumsPath, err := WriteChecksums(dir, names)
	if err != nil {
		t.Fatalf("WriteChecksums: %v", err)
	}
	if _, err := SignChecksums(t.Context(), &fakeGPGSigner{}, checksumsPath); err != nil {
		t.Fatalf("SignChecksums: %v", err)
	}

	localHashes, err := LocalHashList(dir, testBuildTag, testPublishCommit, runtime.Version())
	if err != nil {
		t.Fatalf("LocalHashList: %v", err)
	}
	localHashes.RunID = "777"
	allAssets, _, err = collectDraftAssets(dir)
	if err != nil {
		t.Fatalf("collectDraftAssets: %v", err)
	}
	return dir, localHashes, allAssets
}

func TestDraftUploadsAndIsRerunnable(t *testing.T) {
	dir, _, wantAssets := populateBuiltReleaseFixture(t)
	client := &fakeGitHubClient{}

	// First run creates the draft and uploads every asset.
	res1, err := Draft(t.Context(), &DraftOptions{
		Tag:    testBuildTag,
		Dir:    dir,
		Client: client,
	})
	if err != nil {
		t.Fatalf("Draft (first run): %v", err)
	}
	if !res1.Created {
		t.Errorf("first Draft Created = false, want true")
	}
	if client.createCalls != 1 || client.uploadCalls != 1 {
		t.Errorf("calls = create:%d upload:%d, want 1/1", client.createCalls, client.uploadCalls)
	}
	if !strings.HasSuffix(client.lastNotes, ChangelogFile) {
		t.Errorf("notes file = %q, want %s", client.lastNotes, ChangelogFile)
	}
	if !slices.Equal(client.state.Assets, wantAssets) {
		t.Errorf("uploaded assets = %v, want %v", client.state.Assets, wantAssets)
	}

	// Second run while still a draft skips creation and re-uploads assets (--clobber).
	res2, err := Draft(t.Context(), &DraftOptions{
		Tag:    testBuildTag,
		Dir:    dir,
		Client: client,
	})
	if err != nil {
		t.Fatalf("Draft (re-run): %v", err)
	}
	if res2.Created {
		t.Errorf("re-run Draft Created = true, want false")
	}
	if client.createCalls != 1 || client.uploadCalls != 2 {
		t.Errorf("after re-run calls = create:%d upload:%d, want 1/2", client.createCalls, client.uploadCalls)
	}

	// Already published release is refused (AC-26).
	client.state.Status = ReleaseStatusPublished
	if _, err := Draft(t.Context(), &DraftOptions{
		Tag:    testBuildTag,
		Dir:    dir,
		Client: client,
	}); err == nil {
		t.Fatal("Draft on published release succeeded, want AC-26 refusal")
	} else if operr, ok := errors.AsType[*opererr.Error](err); ok {
		// The correction is today's next digit, which a nightly of today may
		// have moved past the corrected release's digit plus one.
		if operr.Fix() != correctionTagFix {
			t.Errorf("published draft fix = %q, want the command listing today's digits %q", operr.Fix(), correctionTagFix)
		}
		if !strings.Contains(operr.Error(), "one more than the highest digit") {
			t.Errorf("published draft refusal does not state the digit rule:\n%s", operr.Error())
		}
	} else {
		t.Errorf("published draft error is %T, want *opererr.Error", err)
	}

	// Unauthenticated gh is refused before inspecting releases (R-10).
	client.authErr = opererr.New("not logged in", "auth required", ghAuthLoginFix)
	if _, err := Draft(t.Context(), &DraftOptions{
		Tag:    testBuildTag,
		Dir:    dir,
		Client: client,
	}); err == nil {
		t.Fatal("Draft without gh auth succeeded, want R-10 refusal")
	}
}

func TestPublishPublishesOnMatch(t *testing.T) {
	dir, hashes, allAssets := populateBuiltReleaseFixture(t)
	client := &fakeGitHubClient{
		state: ReleaseState{
			Status: ReleaseStatusDraft,
			Assets: allAssets,
		},
		ciHashList: hashes,
	}

	res, err := Publish(t.Context(), &PublishOptions{
		Tag:        testBuildTag,
		Dir:        dir,
		CommitFull: testPublishCommit,
		Client:     client,
	})
	if err != nil {
		t.Fatalf("Publish: %v", err)
	}
	if !res.PublishedRelease || !res.UpdatedTap {
		t.Errorf("PublishResult = %+v, want PublishedRelease=true UpdatedTap=true", res)
	}
	if client.publishCalls != 1 || client.tapCalls != 1 {
		t.Errorf("calls = publish:%d tap:%d, want 1/1", client.publishCalls, client.tapCalls)
	}
	if client.state.Status != ReleaseStatusPublished {
		t.Errorf("release status = %q after matching Publish, want published", client.state.Status)
	}
	if client.lastTapRepo != DefaultTapRepo || client.lastTapPath != TapFormulaPath {
		t.Errorf("tap target = %s:%s, want %s:%s", client.lastTapRepo, client.lastTapPath, DefaultTapRepo, TapFormulaPath)
	}
	if !strings.Contains(client.lastTapBody, "class Ze < Formula") {
		t.Errorf("unexpected tap formula content: %q", client.lastTapBody)
	}
}

func TestPublishRefusesMismatch(t *testing.T) {
	dir, hashes, allAssets := populateBuiltReleaseFixture(t)

	// Tamper with one artifact digest in CI's hash list.
	badCI := hashes
	badCI.Hashes = maps.Clone(hashes.Hashes)
	tampered := "ze_" + testBuildTag + "_linux_amd64.tar.gz"
	badCI.Hashes[tampered] = strings.Repeat("f", 64)

	client := &fakeGitHubClient{
		state: ReleaseState{
			Status: ReleaseStatusDraft,
			Assets: allAssets,
		},
		ciHashList: badCI,
	}

	_, err := Publish(t.Context(), &PublishOptions{
		Tag:        testBuildTag,
		Dir:        dir,
		CommitFull: testPublishCommit,
		Client:     client,
	})
	if err == nil {
		t.Fatal("Publish succeeded on hash mismatch, want AC-29 refusal")
	}
	if _, ok := errors.AsType[*opererr.Error](err); !ok {
		t.Errorf("mismatch error is %T, want *opererr.Error", err)
	}
	if !strings.Contains(err.Error(), tampered) {
		t.Errorf("mismatch error does not name %s:\n%s", tampered, err.Error())
	}
	if client.state.Status != ReleaseStatusDraft || client.publishCalls != 0 || client.tapCalls != 0 {
		t.Errorf("mismatch touched release or tap: status=%q publishCalls=%d tapCalls=%d", client.state.Status, client.publishCalls, client.tapCalls)
	}

	// Incomplete draft release (R-7) is also refused before publishing.
	partialClient := &fakeGitHubClient{
		state: ReleaseState{
			Status: ReleaseStatusDraft,
			Assets: allAssets[:len(allAssets)-1],
		},
		ciHashList: hashes,
	}
	if _, err := Publish(t.Context(), &PublishOptions{
		Tag:        testBuildTag,
		Dir:        dir,
		CommitFull: testPublishCommit,
		Client:     partialClient,
	}); err == nil {
		t.Fatal("Publish succeeded on incomplete draft asset set, want R-7 refusal")
	} else if partialClient.publishCalls != 0 || partialClient.tapCalls != 0 {
		t.Errorf("incomplete draft still called publish/tap: %d/%d", partialClient.publishCalls, partialClient.tapCalls)
	}
}

func TestPublishRetriesTapOnly(t *testing.T) {
	dir, hashes, allAssets := populateBuiltReleaseFixture(t)
	client := &fakeGitHubClient{
		state: ReleaseState{
			Status: ReleaseStatusPublished, // already published earlier (AC-30, R-8)
			Assets: allAssets,
		},
		ciHashList: hashes,
	}

	res, err := Publish(t.Context(), &PublishOptions{
		Tag:        testBuildTag,
		Dir:        dir,
		CommitFull: testPublishCommit,
		Client:     client,
	})
	if err != nil {
		t.Fatalf("Publish (tap retry): %v", err)
	}
	if res.PublishedRelease {
		t.Errorf("PublishedRelease = true on already-published release, want false (AC-30)")
	}
	if !res.UpdatedTap {
		t.Errorf("UpdatedTap = false, want true")
	}
	if client.publishCalls != 0 {
		t.Errorf("publishCalls = %d, want 0 when already published", client.publishCalls)
	}
	if client.tapCalls != 1 {
		t.Errorf("tapCalls = %d, want 1", client.tapCalls)
	}
}
