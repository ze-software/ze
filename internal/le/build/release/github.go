// Design: docs/architecture/appliance/release-build.md -- GitHub draft upload, CI hash-gated publish, and Homebrew tap Contents API update.
// Related: compare.go -- CompareHashLists publish gate; actions.go -- wires `draft` and `publish` verbs (AC-26, AC-28, AC-29, AC-30, R-7..R-10).
package buildrelease

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/version"
)

const (
	// DefaultTapRepo is the Homebrew tap repository updated by `publish` via
	// the GitHub Contents API (never via `git push`).
	DefaultTapRepo = "ze-software/homebrew-tap"
	// TapFormulaPath is the formula path inside the Homebrew tap repository.
	TapFormulaPath = "Formula/ze.rb"
	// ReleaseRebuildWorkflow is the read-only CI witness workflow filename.
	ReleaseRebuildWorkflow = "release-rebuild.yml"
	// HashListArtifactName is the GitHub Actions artifact name uploaded by
	// ReleaseRebuildWorkflow holding hashes.json.
	HashListArtifactName = "release-hashes"

	ghAuthLoginFix = "gh auth login"
)

// ReleaseStatus distinguishes the three mutually exclusive states of a GitHub
// release for a tag.
type ReleaseStatus string

const (
	// ReleaseStatusAbsent indicates no GitHub release exists for the tag.
	ReleaseStatusAbsent ReleaseStatus = "absent"
	// ReleaseStatusDraft indicates a mutable draft GitHub release exists.
	ReleaseStatusDraft ReleaseStatus = "draft"
	// ReleaseStatusPublished indicates an immutable published release exists.
	ReleaseStatusPublished ReleaseStatus = "published"
)

// ReleaseState describes an existing GitHub release for a tag.
type ReleaseState struct {
	Status ReleaseStatus
	Assets []string
}

// GitHubClient abstracts GitHub CLI / API operations for `draft` and `publish`
// so production calls `gh` and unit tests use an in-memory fake client.
type GitHubClient interface {
	CheckAuth(ctx context.Context) error
	ViewRelease(ctx context.Context, repo, tag string) (ReleaseState, error)
	CreateDraftRelease(ctx context.Context, repo, tag, notesFile string) error
	UploadReleaseAssets(ctx context.Context, repo, tag string, files []string) error
	PublishRelease(ctx context.Context, repo, tag string) error
	DownloadRebuildHashList(ctx context.Context, repo, tag, commitFull string) (HashList, error)
	UpdateTapFormula(ctx context.Context, tapRepo, formulaPath, tag string, content []byte) error
}

// GHCLIClient implements GitHubClient using the local `gh` binary.
type GHCLIClient struct {
	Program string
}

// NewGHCLIClient returns the default `gh`-backed GitHubClient.
func NewGHCLIClient() *GHCLIClient {
	return &GHCLIClient{Program: ghProgram}
}

func (c *GHCLIClient) program() string {
	if c.Program != "" {
		return c.Program
	}
	return ghProgram
}

// CheckAuth verifies `gh` is authenticated before any release mutation (R-10).
func (c *GHCLIClient) CheckAuth(ctx context.Context) error {
	cmd := exec.CommandContext(ctx, c.program(), "auth", "status") //nolint:gosec // fixed gh auth probe
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		cause := err
		if msg != "" {
			cause = errors.New(msg)
		}
		return opererr.Wrap(
			cause,
			"GitHub CLI is not authenticated",
			"Drafting and publishing releases require an authenticated gh session.",
			ghAuthLoginFix,
		)
	}
	return nil
}

type ghReleaseViewJSON struct {
	IsDraft bool `json:"isDraft"`
	Assets  []struct {
		Name string `json:"name"`
	} `json:"assets"`
}

// ViewRelease inspects whether a release exists for tag and lists its assets.
func (c *GHCLIClient) ViewRelease(ctx context.Context, repo, tag string) (ReleaseState, error) {
	cmd := exec.CommandContext( //nolint:gosec // fixed gh release view subcommand
		ctx,
		c.program(),
		"release", "view", tag,
		"--repo", repo,
		"--json", "isDraft,assets",
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		lower := strings.ToLower(msg)
		if strings.Contains(lower, "release not found") {
			return ReleaseState{Status: ReleaseStatusAbsent}, nil
		}
		if strings.Contains(lower, "http 404") {
			return ReleaseState{Status: ReleaseStatusAbsent}, nil
		}
		cause := err
		if msg != "" {
			cause = errors.New(msg)
		}
		return ReleaseState{}, opererr.Wrap(
			cause,
			"cannot inspect GitHub release "+tag+" in "+repo,
			"Release draft and publish steps check whether the release already exists.",
			"gh release view "+tag+" --repo "+repo,
		)
	}
	var decoded ghReleaseViewJSON
	if err := json.Unmarshal(stdout.Bytes(), &decoded); err != nil {
		return ReleaseState{}, err
	}
	assets := make([]string, 0, len(decoded.Assets))
	for _, asset := range decoded.Assets {
		assets = append(assets, asset.Name)
	}
	slices.Sort(assets)
	status := ReleaseStatusPublished
	if decoded.IsDraft {
		status = ReleaseStatusDraft
	}
	return ReleaseState{
		Status: status,
		Assets: assets,
	}, nil
}

// CreateDraftRelease creates a draft GitHub release on tag with notesFile.
func (c *GHCLIClient) CreateDraftRelease(ctx context.Context, repo, tag, notesFile string) error {
	cmd := exec.CommandContext( //nolint:gosec // fixed gh release create subcommand
		ctx,
		c.program(),
		"release", "create", tag,
		"--repo", repo,
		"--draft",
		"--title", tag,
		"--notes-file", notesFile,
	)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		cause := err
		if msg != "" {
			cause = errors.New(msg)
		}
		return opererr.Wrap(
			cause,
			"cannot create draft GitHub release "+tag+" in "+repo,
			"Ensure the signed tag has been pushed to "+repo+" and your token has release write access.",
			"git push origin "+tag,
		)
	}
	return nil
}

// UploadReleaseAssets uploads files to an existing draft release using
// `--clobber` so re-running `draft` cleanly replaces interrupted uploads (R-7).
func (c *GHCLIClient) UploadReleaseAssets(ctx context.Context, repo, tag string, files []string) error {
	args := make([]string, 0, 6+len(files))
	args = append(args, "release", "upload", tag, "--repo", repo, "--clobber")
	args = append(args, files...)
	cmd := exec.CommandContext(ctx, c.program(), args...) //nolint:gosec // fixed gh release upload subcommand
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		cause := err
		if msg != "" {
			cause = errors.New(msg)
		}
		return opererr.Wrap(
			cause,
			"cannot upload release assets to draft "+tag+" in "+repo,
			"Re-run draft to replace any partially uploaded assets before publishing.",
			"./le build release draft tag "+tag,
		)
	}
	return nil
}

// PublishRelease flips an existing draft release to published (`--draft=false`).
func (c *GHCLIClient) PublishRelease(ctx context.Context, repo, tag string) error {
	cmd := exec.CommandContext( //nolint:gosec // fixed gh release edit subcommand
		ctx,
		c.program(),
		"release", "edit", tag,
		"--repo", repo,
		"--draft=false",
	)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		cause := err
		if msg != "" {
			cause = errors.New(msg)
		}
		return opererr.Wrap(
			cause,
			"cannot publish GitHub release "+tag+" in "+repo,
			"Ensure the draft release exists and your token has permission to publish releases.",
			"gh release view "+tag+" --repo "+repo,
		)
	}
	return nil
}

type ghRebuildRunJSON struct {
	DatabaseID int64  `json:"databaseId"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	HeadBranch string `json:"headBranch"`
}

// DownloadRebuildHashList finds the successful `release-rebuild.yml` workflow
// run for tag/commitFull, downloads its `release-hashes` artifact, and parses
// `hashes.json` (AC-27, R-9).
func (c *GHCLIClient) DownloadRebuildHashList(ctx context.Context, repo, tag, commitFull string) (HashList, error) {
	listCmd := exec.CommandContext( //nolint:gosec // fixed gh run list subcommand
		ctx,
		c.program(),
		"run", "list",
		"--repo", repo,
		"--workflow", ReleaseRebuildWorkflow,
		"--commit", commitFull,
		"--json", "databaseId,status,conclusion,headBranch",
	)
	var stdout, stderr bytes.Buffer
	listCmd.Stdout = &stdout
	listCmd.Stderr = &stderr
	if err := listCmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		cause := err
		if msg != "" {
			cause = errors.New(msg)
		}
		return HashList{}, opererr.Wrap(
			cause,
			"cannot query "+ReleaseRebuildWorkflow+" runs for tag "+tag,
			"Publishing requires downloading the CI rebuild hash list from GitHub Actions.",
			"gh run list --repo "+repo+" --workflow "+ReleaseRebuildWorkflow,
		)
	}

	var runs []ghRebuildRunJSON
	if err := json.Unmarshal(stdout.Bytes(), &runs); err != nil {
		return HashList{}, err
	}

	var runID int64
	for _, run := range runs {
		if run.Status != "completed" {
			continue
		}
		if run.Conclusion != "success" {
			continue
		}
		if run.HeadBranch == tag {
			runID = run.DatabaseID
			break
		}
		if runID == 0 {
			runID = run.DatabaseID
		}
	}
	if runID == 0 {
		return HashList{}, opererr.New(
			"no successful "+ReleaseRebuildWorkflow+" run found for tag "+tag+" (commit "+commitFull+")",
			"Wait for the read-only CI rebuild workflow triggered by pushing tag "+tag+" to finish before publishing.",
			"gh run list --repo "+repo+" --workflow "+ReleaseRebuildWorkflow+" --commit "+commitFull,
		)
	}

	tmpDir, err := os.MkdirTemp("", "ze-ci-hashes-*")
	if err != nil {
		return HashList{}, err
	}
	defer os.RemoveAll(tmpDir) //nolint:errcheck // temporary downloaded artifact directory

	var runIDBuf textbuf.Buffer
	runIDBuf.Int(runID)
	runIDStr := runIDBuf.String()
	dlCmd := exec.CommandContext( //nolint:gosec // fixed gh run download subcommand
		ctx,
		c.program(),
		"run", "download", runIDStr,
		"--repo", repo,
		"--name", HashListArtifactName,
		"--dir", tmpDir,
	)
	var dlStderr bytes.Buffer
	dlCmd.Stderr = &dlStderr
	if err := dlCmd.Run(); err != nil {
		msg := strings.TrimSpace(dlStderr.String())
		cause := err
		if msg != "" {
			cause = errors.New(msg)
		}
		return HashList{}, opererr.Wrap(
			cause,
			"cannot download "+HashListArtifactName+" artifact from run "+runIDStr,
			"Publishing requires the CI rebuild hashes.json artifact to verify every release file.",
			"gh run view "+runIDStr+" --repo "+repo,
		)
	}

	list, err := ReadHashList(filepath.Join(tmpDir, HashListFile))
	if err != nil {
		return HashList{}, err
	}
	if list.RunID == "" {
		list.RunID = runIDStr
	}
	return list, nil
}

type ghContentsPayload struct {
	Message string `json:"message"`
	Content string `json:"content"`
	SHA     string `json:"sha,omitempty"`
}

// UpdateTapFormula updates Formula/ze.rb in tapRepo through the GitHub
// Contents API (`gh api --method PUT repos/<tap>/contents/<path>`) without
// ever pushing a git ref (AC-28, AC-30).
func (c *GHCLIClient) UpdateTapFormula(ctx context.Context, tapRepo, formulaPath, tag string, content []byte) error {
	endpoint := "repos/" + tapRepo + "/contents/" + formulaPath

	var existingSHA string
	getCmd := exec.CommandContext(ctx, c.program(), "api", endpoint, "--jq", ".sha") //nolint:gosec // fixed gh api contents GET
	var getOut, getErr bytes.Buffer
	getCmd.Stdout = &getOut
	getCmd.Stderr = &getErr
	if err := getCmd.Run(); err == nil {
		existingSHA = strings.TrimSpace(getOut.String())
	} else {
		lower := strings.ToLower(getErr.String())
		if !strings.Contains(lower, "404") && !strings.Contains(lower, "not found") {
			return opererr.Wrap(
				errors.New(strings.TrimSpace(getErr.String())),
				"cannot read existing "+formulaPath+" in "+tapRepo,
				"Updating the Homebrew tap formula requires checking its current blob SHA via the GitHub Contents API.",
				"gh api "+endpoint,
			)
		}
	}

	payload := ghContentsPayload{
		Message: "ze " + tag,
		Content: base64.StdEncoding.EncodeToString(content),
		SHA:     existingSHA,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	putCmd := exec.CommandContext( //nolint:gosec // fixed gh api contents PUT
		ctx,
		c.program(),
		"api", "--method", "PUT", endpoint, "--input", "-",
	)
	putCmd.Stdin = bytes.NewReader(body)
	var putStderr bytes.Buffer
	putCmd.Stderr = &putStderr
	if err := putCmd.Run(); err != nil {
		msg := strings.TrimSpace(putStderr.String())
		cause := err
		if msg != "" {
			cause = errors.New(msg)
		}
		return opererr.Wrap(
			cause,
			"cannot update "+formulaPath+" in Homebrew tap "+tapRepo,
			"Re-running publish after a release is already published retries ONLY the Homebrew tap update (AC-30).",
			"./le build release publish tag "+tag,
		)
	}
	return nil
}

// DraftOptions configures `Draft` (`le build release draft`).
type DraftOptions struct {
	RepoRoot string
	Tag      string
	Repo     string
	Dir      string
	Client   GitHubClient
}

// DraftResult is the structured answer of `le build release draft`.
type DraftResult struct {
	Tag     string   `json:"tag"`
	Repo    string   `json:"repo"`
	Dir     string   `json:"dir"`
	Created bool     `json:"created"`
	Assets  []string `json:"assets"`
}

// correctionTagWhy states how the correction of a published release is
// tagged. A correction is a new release of the current UTC day, whatever day
// the release it corrects names, and the nightlies and the releases of a day
// share its digits: the digit after the corrected release's may already be a
// nightly's, so the correction takes one more than the highest digit today used.
const correctionTagWhy = "Published GitHub releases are immutable; draft refuses to modify a published release (AC-26). " +
	"A correction is a new release tag of today: one more than the highest digit today's nightlies and release tags used, " +
	"or 1 when none used a digit above 0, after today's YY.WW.D, which date -u +%g.%V.%u prints."

// correctionTagFix lists the digits the current UTC day already used: the
// live nightly's version, whose digit counts when it names today, and
// today's release tags.
const correctionTagFix = "curl -s " + nightlyBuildURL + `; git fetch --tags origin; git tag -l "$(date -u +%g.%V.%u)[1-9]"`

// Draft creates or updates a draft GitHub release on opts.Tag using
// CHANGELOG.md as notes and uploads every built asset with `--clobber`
// (AC-26, R-7, R-10). It refuses if the release is already published.
func Draft(ctx context.Context, opts *DraftOptions) (DraftResult, error) {
	if opts == nil {
		return DraftResult{}, opererr.New(
			"release draft options are nil",
			"Drafting a release requires a CalVer tag and built artifacts directory.",
			targetsCommand,
		)
	}
	parsed, err := version.ParseRelease(opts.Tag)
	if err != nil {
		return DraftResult{}, err
	}
	tag := parsed.String()
	repo := opts.Repo
	if repo == "" {
		repo = DefaultGitHubRepo
	}
	dir := resolveOutputDir(opts.RepoRoot, tag, opts.Dir)
	client := opts.Client
	if client == nil {
		client = NewGHCLIClient()
	}

	if err := client.CheckAuth(ctx); err != nil {
		return DraftResult{}, err
	}

	changelogPath := filepath.Join(dir, ChangelogFile)
	if _, err := os.Stat(changelogPath); err != nil {
		return DraftResult{}, opererr.Wrap(
			err,
			"missing "+ChangelogFile+" in "+dir,
			"Draft releases use "+ChangelogFile+" as the release notes body.",
			"./le build release build tag "+tag,
		)
	}

	assetNames, assetPaths, err := collectDraftAssets(dir)
	if err != nil {
		return DraftResult{}, err
	}

	state, err := client.ViewRelease(ctx, repo, tag)
	if err != nil {
		return DraftResult{}, err
	}
	if state.Status == ReleaseStatusPublished {
		return DraftResult{}, opererr.New(
			"GitHub release "+tag+" in "+repo+" is already published",
			correctionTagWhy,
			correctionTagFix,
		)
	}

	created := false
	if state.Status == ReleaseStatusAbsent {
		if err := client.CreateDraftRelease(ctx, repo, tag, changelogPath); err != nil {
			return DraftResult{}, err
		}
		created = true
	}

	if err := client.UploadReleaseAssets(ctx, repo, tag, assetPaths); err != nil {
		return DraftResult{}, err
	}

	return DraftResult{
		Tag:     tag,
		Repo:    repo,
		Dir:     dir,
		Created: created,
		Assets:  assetNames,
	}, nil
}

// PublishOptions configures `Publish` (`le build release publish`).
type PublishOptions struct {
	RepoRoot   string
	Tag        string
	Repo       string
	TapRepo    string
	Dir        string
	CommitFull string
	GoVersion  string
	GateDeps   GateDeps
	Client     GitHubClient
}

// PublishResult is the structured answer of `le build release publish`.
type PublishResult struct {
	Tag              string `json:"tag"`
	Repo             string `json:"repo"`
	TapRepo          string `json:"tap-repo"`
	PublishedRelease bool   `json:"published-release"`
	UpdatedTap       bool   `json:"updated-tap"`
	MatchedArtifacts int    `json:"matched-artifacts"`
}

// Publish compares local release artifacts in opts.Dir against the CI rebuild
// hash list from `release-rebuild.yml` (hashing `.rpm` files past their
// signature header), verifies the draft release's uploaded asset set matches
// `checksums.txt`, publishes the draft on a full match, and pushes `ze.rb` to
// the Homebrew tap via the GitHub Contents API (AC-28, AC-29, AC-30, R-7..R-10).
// If the release is already published and hashes match, Publish skips
// publishing the release and retries only the tap update (AC-30, R-8).
func Publish(ctx context.Context, opts *PublishOptions) (PublishResult, error) {
	if opts == nil {
		return PublishResult{}, opererr.New(
			"release publish options are nil",
			"Publishing a release requires a CalVer tag and built artifacts directory.",
			targetsCommand,
		)
	}
	parsed, err := version.ParseRelease(opts.Tag)
	if err != nil {
		return PublishResult{}, err
	}
	tag := parsed.String()
	repo := opts.Repo
	if repo == "" {
		repo = DefaultGitHubRepo
	}
	tapRepo := opts.TapRepo
	if tapRepo == "" {
		tapRepo = DefaultTapRepo
	}
	dir := resolveOutputDir(opts.RepoRoot, tag, opts.Dir)
	goVersion := opts.GoVersion
	if goVersion == "" {
		goVersion = runtime.Version()
	}
	client := opts.Client
	if client == nil {
		client = NewGHCLIClient()
	}

	if err := client.CheckAuth(ctx); err != nil {
		return PublishResult{}, err
	}

	commitFull := opts.CommitFull
	if commitFull == "" {
		meta, metaErr := ResolveTagMetadata(ctx, opts.RepoRoot, tag, opts.GateDeps)
		if metaErr != nil {
			return PublishResult{}, metaErr
		}
		commitFull = meta.CommitFull
	}

	formulaPath := filepath.Join(dir, FormulaFile)
	formulaBytes, err := os.ReadFile(formulaPath) //nolint:gosec // built formula path under release output directory
	if err != nil {
		return PublishResult{}, opererr.Wrap(
			err,
			"missing "+FormulaFile+" in "+dir,
			"Publishing pushes "+FormulaFile+" to "+tapRepo+" after verifying CI hashes.",
			"./le build release build tag "+tag,
		)
	}

	expectedAssets, _, err := collectDraftAssets(dir)
	if err != nil {
		return PublishResult{}, err
	}

	localHashes, err := LocalHashList(dir, tag, commitFull, goVersion)
	if err != nil {
		return PublishResult{}, err
	}
	ciHashes, err := client.DownloadRebuildHashList(ctx, repo, tag, commitFull)
	if err != nil {
		return PublishResult{}, err
	}
	if err := CompareHashLists(localHashes, ciHashes); err != nil {
		return PublishResult{}, err
	}

	state, err := client.ViewRelease(ctx, repo, tag)
	if err != nil {
		return PublishResult{}, err
	}
	if state.Status == ReleaseStatusAbsent {
		return PublishResult{}, opererr.New(
			"no GitHub release exists for tag "+tag+" in "+repo,
			"Upload built artifacts to a draft release before publishing.",
			"./le build release draft tag "+tag,
		)
	}
	if err := verifyReleaseAssetSet(tag, expectedAssets, state.Assets); err != nil {
		return PublishResult{}, err
	}

	publishedRelease := false
	if state.Status == ReleaseStatusDraft {
		if err := client.PublishRelease(ctx, repo, tag); err != nil {
			return PublishResult{}, err
		}
		publishedRelease = true
	}

	if err := client.UpdateTapFormula(ctx, tapRepo, TapFormulaPath, tag, formulaBytes); err != nil {
		return PublishResult{}, err
	}

	return PublishResult{
		Tag:              tag,
		Repo:             repo,
		TapRepo:          tapRepo,
		PublishedRelease: publishedRelease,
		UpdatedTap:       true,
		MatchedArtifacts: len(localHashes.Hashes),
	}, nil
}

// collectDraftAssets reads checksums.txt in dir, verifies every listed file
// exists, and returns the sorted list of release asset names and full paths
// (every file in checksums.txt plus checksums.txt and checksums.txt.asc when
// present on disk).
func collectDraftAssets(dir string) (names, paths []string, err error) {
	checksumsPath := filepath.Join(dir, ChecksumsFile)
	entries, err := ParseChecksumsFile(checksumsPath)
	if err != nil {
		return nil, nil, err
	}

	seen := make(map[string]bool, len(entries)+2)
	addFile := func(name string) error {
		if seen[name] {
			return nil
		}
		full := filepath.Join(dir, name)
		info, statErr := os.Stat(full)
		if statErr != nil {
			return opererr.Wrap(
				statErr,
				"missing release asset "+name+" listed in "+ChecksumsFile,
				"Every asset listed in "+ChecksumsFile+" must exist in "+dir+" before drafting or publishing.",
				"verify built artifacts in "+dir,
			)
		}
		if info.IsDir() {
			return opererr.New(
				"release asset "+name+" in "+dir+" is a directory",
				"Release assets must be regular files.",
				"verify built artifacts in "+dir,
			)
		}
		seen[name] = true
		names = append(names, name)
		return nil
	}

	for _, entry := range entries {
		if err := addFile(entry.Name); err != nil {
			return nil, nil, err
		}
	}
	if err := addFile(ChecksumsFile); err != nil {
		return nil, nil, err
	}
	if _, statErr := os.Stat(filepath.Join(dir, ChecksumsSigFile)); statErr == nil {
		if err := addFile(ChecksumsSigFile); err != nil {
			return nil, nil, err
		}
	} else if !errors.Is(statErr, fs.ErrNotExist) {
		return nil, nil, statErr
	}

	slices.Sort(names)
	paths = make([]string, 0, len(names))
	for _, name := range names {
		paths = append(paths, filepath.Join(dir, name))
	}
	return names, paths, nil
}

func verifyReleaseAssetSet(tag string, wantAssets, gotAssets []string) error {
	want := slices.Clone(wantAssets)
	got := slices.Clone(gotAssets)
	slices.Sort(want)
	slices.Sort(got)

	if slices.Equal(want, got) {
		return nil
	}

	wantSet := make(map[string]bool, len(want))
	for _, name := range want {
		wantSet[name] = true
	}
	gotSet := make(map[string]bool, len(got))
	for _, name := range got {
		gotSet[name] = true
	}

	var missing, extra []string
	for _, name := range want {
		if !gotSet[name] {
			missing = append(missing, name)
		}
	}
	for _, name := range got {
		if !wantSet[name] {
			extra = append(extra, name)
		}
	}

	var problem textbuf.Buffer
	problem.Str("GitHub release ").Str(tag).Str(" asset set does not match ").Str(ChecksumsFile)
	if len(missing) > 0 {
		problem.Str("; missing from draft: ").Str(strings.Join(missing, ", "))
	}
	if len(extra) > 0 {
		problem.Str("; unexpected on draft: ").Str(strings.Join(extra, ", "))
	}
	return opererr.New(
		problem.String(),
		"Publishing refuses an incomplete or mismatched draft release (R-7); re-run draft to upload the exact asset set.",
		"./le build release draft tag "+tag,
	)
}
