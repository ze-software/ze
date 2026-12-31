// Design: docs/contributing/running-commands.md -- "Scratch files", the liveness stores of the store trim
// Related: storetrim.go -- trimStores, which runs this pass after the caches
// Related: cachetrim.go -- treeBytes, the allocated-size walk both passes share
// Detail: launchershare.go -- the row that makes identical named builds share their content
// Related: gotemptrim.go -- the rows of the temp directories Go falls back to

package scratch

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
	"github.com/ze-software/ze/internal/le/procscan"
	"github.com/ze-software/ze/internal/le/session"
)

// The ages a liveness store must reach before the trim may remove it (owner
// decision D-3, fixed constants, not settings). Each is a floor on top of the
// liveness rule, never instead of it.
const (
	// launcherIdleAge: the `le` script rewrites bin/le-<name>/le on every call
	// under that name, so a day without a rewrite is a day nobody used it, and
	// a reclaimed name costs one warm rebuild.
	launcherIdleAge = 24 * time.Hour
	// testbinIdleAge: a functional run builds its testbin and removes it when
	// it ends; one older than this outlived its run.
	testbinIdleAge = 6 * time.Hour
	// goBuildIdleAge and testTempIdleAge: a test binary removes its
	// t.TempDir() parents and the go command its go-build* work directory when
	// they end, so what stays under the test temp base is what a killed
	// command left. A work directory is 0.5-0.7G, so its floor is short: a
	// live one's mtime moves each time a bNNN child comes or goes. That holds only while packages build: once a test binary
	// or a `go run` program runs, its $WORK gets no new child, and the program
	// still executes from there (a fuzz coordinator re-execs os.Args[0], and
	// tests re-exec os.Executable()). The floor alone would remove it under a
	// run longer than 2h, so an old work directory is also kept while a
	// running process names it in its argv (workDirInUse). A t.TempDir()
	// parent's mtime moves only when the test makes another temp dir, so its
	// floor is longer than le's default test-binary timeout
	// (gotoolchain.DefaultTestTimeout) by far, and age alone judges it: a run
	// given a -timeout or -fuzztime longer than that floor, or -timeout 0, can
	// outlive it and lose its parent.
	goBuildIdleAge  = 2 * time.Hour
	testTempIdleAge = 6 * time.Hour
	// buildStagingIdleAge: a builder writes into its .staging-<pid> directory
	// while it compiles and renames it away within minutes, so one whose
	// newest file is an hour old belongs to a builder that died.
	buildStagingIdleAge = time.Hour
	// agentFileIdleAge: an agent's own binary or scratch tree directly in bin/
	// (a mutation tester, a probe) is rebuilt on each use, so a day with no
	// write anywhere in it is a day nobody used it.
	agentFileIdleAge = 24 * time.Hour
	// commitArtifactIdleAge: spent commit scripts stay briefly so an accidental
	// rerun reports the missing message file with its `git log` check, while
	// abandoned scripts, private indexes and messages older than a week are no
	// longer active preparations.
	commitArtifactIdleAge = 7 * 24 * time.Hour
	// exportVendorIdleAge: cached vendor trees under cache/export-vendor/ stay
	// warm for a day while the newest tree is always kept, so active HEAD
	// exports stay instant and stale trees from older vendor updates are
	// reclaimed.
	exportVendorIdleAge = 24 * time.Hour
	// buildsKept is how many builds of each platform stay in bin/builds: the
	// newest, which the launcher runs, and the one before it, which
	// `./le rollback` falls back to.
	buildsKept = 2
	// goBuildPrefix names the go command's work directories (cmd/go, $WORK).
	goBuildPrefix = "go-build"
	// startSlack absorbs the second of rounding in a ps-measured start time. A
	// process that started after the testbin was made does not own it (pid
	// reuse), and the slack keeps a jittered owner from looking like reuse.
	startSlack = time.Minute
)

// The liveness store rows and skip reasons.
const (
	launcherStore        = "launchers"
	sessionStore         = "sessions"
	testbinStore         = "testbins"
	testTempStore        = "test-temp"
	buildsStore          = "builds"
	agentFilesStore      = "agent-files"
	commitArtifactsStore = "commit-artifacts"
	exportVendorStore    = "export-vendor"
	launcherShareStore   = "le-sharing"
	noSessionRoot        = "no tmp/session directory"
	testbinPIDPrefix     = "testbin-pid-"
	scratchSubdir        = "scratch"
)

// livenessPass is what one liveness trim reads besides the tree: the clock,
// whether host processes are visible (scope), the process table scanned once,
// and the operations a test replaces. judge is session.JudgeWithScope bound to
// the checkout; startedAt is procscan.StartTime; remove is os.RemoveAll.
// scanError says why the host's process table could not be read, and is empty
// when processes holds it: an empty table and an unread one are different
// answers, and only the first proves nothing runs.
type livenessPass struct {
	now       time.Time
	scope     procscan.ScopeAnswer
	processes []procscan.Process
	scanError string
	judge     func([]procscan.Process) (session.Judgement, error)
	startedAt func(pid int) time.Time
	remove    func(path string) error

	// workDirAge is the floor of a go-build* directory in this pass
	// (cacheFloorNow). Zero means no pass worked it out: goBuildIdleAge holds.
	workDirAge time.Duration
}

// processesUnseen answers why this pass cannot tell which process uses an
// entry, as the skip or the error a row reports for it: a skip inside a guest
// or a container, where host processes are not visible, and an error when the
// scope probe or the scan failed. Both are empty when the host's process
// table was read.
func (pass *livenessPass) processesUnseen() (skipped, failed string) {
	switch pass.scope.Scope {
	case procscan.ProcessScopeHost:
		return "", pass.scanError
	case procscan.ProcessScopeIsolated:
		return pass.scope.Reason, ""
	case procscan.ProcessScopeUnknown:
		return "", pass.scope.Reason
	case procscan.ProcessScopeUnspecified:
		panic("BUG: liveness pass with unspecified process scope")
	default:
		panic("BUG: liveness pass with unknown process scope")
	}
}

// trimLiveness trims the stores a live session or host process may be using:
// named launchers, session directories, orphaned testbins, the launcher's
// builds, agents' own entries in bin/, commit artifacts and exported vendor
// trees. The named launchers it keeps then share their content where they are
// identical (shareLaunchers). It answers one row for each, in the order of
// livenessRows.
//
// Inside an isolated QEMU guest or container (ProcessScopeIsolated), host
// processes are not visible so every row skips and removes nothing. When the
// scope probe cannot read host state (ProcessScopeUnknown), every row fails
// closed with the probe error and removes nothing. On the host
// (ProcessScopeHost), trimming runs regardless of which agent harness (Claude,
// Codex, Antigravity) or shell is open.
func trimLiveness(ctx context.Context, root string, pass *livenessPass) []StoreTrim {
	rows := livenessRows(root)
	switch pass.scope.Scope {
	case procscan.ProcessScopeHost:
		// Host processes are visible; proceed below.
	case procscan.ProcessScopeIsolated:
		for index := range rows {
			rows[index].Skipped = pass.scope.Reason
		}
		return rows
	case procscan.ProcessScopeUnknown:
		for index := range rows {
			rows[index].Error = pass.scope.Reason
		}
		return rows
	case procscan.ProcessScopeUnspecified:
		panic("BUG: trimLiveness called with unspecified process scope")
	default:
		panic("BUG: trimLiveness called with unknown process scope")
	}
	trimLaunchers(ctx, &rows[0], pass)
	trimBuilds(ctx, &rows[3], pass)
	trimAgentFiles(ctx, &rows[4], pass)
	trimCommitArtifacts(ctx, &rows[5], pass)
	trimExportVendor(ctx, &rows[6], pass)
	shareLaunchers(ctx, root, &rows[7], buildOperations{clone: cloneFile, hash: hashFile})
	kept, unwalked := trimSessions(ctx, &rows[1], pass)
	if unwalked != "" {
		rows[2].Skipped = unwalked
		return rows
	}
	trimTestbins(ctx, &rows[2], kept, pass)
	return rows
}

// livenessRows answers the liveness rows, untouched, in report order:
// launchers, sessions, testbins, builds, agent files, commit artifacts,
// export-vendor, launcher sharing. trimLiveness indexes them in this order.
func livenessRows(root string) []StoreTrim {
	return []StoreTrim{
		{Name: launcherStore, Path: filepath.Join(root, "bin")},
		{Name: sessionStore, Path: session.RootDir(root)},
		{Name: testbinStore, Path: session.RootDir(root)},
		{Name: buildsStore, Path: gotoolchain.BuildsDir(root)},
		{Name: agentFilesStore, Path: filepath.Join(root, "bin")},
		{Name: commitArtifactsStore, Path: filepath.Join(root, "tmp")},
		{Name: exportVendorStore, Path: filepath.Join(root, "cache", "export-vendor")},
		{Name: launcherShareStore, Path: filepath.Join(root, "bin")},
	}
}

// trimLaunchers removes each bin/le-<name>/ that nobody has rebuilt or run
// for a day. bin/le and bin/ze* never reach the remove call: NamedLauncherName
// answers only a bin/le-<name> directory. A leftover bin/le-<uname> from the
// launcher before bin/builds is one of those, and goes once idle.
func trimLaunchers(ctx context.Context, row *StoreTrim, pass *livenessPass) {
	entries, err := os.ReadDir(row.Path)
	if errors.Is(err, fs.ErrNotExist) {
		row.Skipped = noBinDirectory
		return
	}
	if err != nil {
		row.Error = err.Error()
		return
	}
	for _, entry := range entries {
		name, ok := gotoolchain.NamedLauncherName(entry.Name())
		if !ok {
			continue
		}
		dir := gotoolchain.NamedLauncherDir(filepath.Dir(row.Path), name)
		size := measureEntry(row, dir)
		if !entry.IsDir() {
			// The script makes a directory; a file or a symbolic link under
			// the name is not its, and the trim removes only what it makes.
			row.Kept++
			continue
		}
		idle, idleErr := session.TreeIdle(dir, pass.now, launcherIdleAge)
		if idleErr != nil {
			row.Error = idleErr.Error()
			row.Kept++
			continue
		}
		if !idle {
			row.Kept++
			continue
		}
		if pathNamedInArgv(pass.processes, strings.TrimPrefix(gotoolchain.NamedLauncherDir("", name), string(filepath.Separator))) {
			row.Kept++
			continue
		}
		removeLivenessEntry(ctx, row, pass, dir, size)
	}
}

// trimBuilds removes what the launcher leaves in bin/builds and every
// bin/builds-<zone> directory once nothing needs it (AC-12): builds older than
// the newest buildsKept of their platform, a rolled-back or failed build once a
// newer one landed, a staging directory whose builder died, and the legacy
// binary once a build of this checkout's platform exists. Each also needs no
// running process to name its path, so a command still running from a
// superseded build keeps its file. The lock and any entry the launcher does not
// write are never removed.
func trimBuilds(ctx context.Context, row *StoreTrim, pass *livenessPass) {
	found := trimBuildsDir(ctx, row, pass, row.Path, gotoolchain.BuildsDir(""))
	binDir := filepath.Dir(row.Path)
	defaultName := filepath.Base(row.Path)
	entries, err := os.ReadDir(binDir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		if row.Error == "" {
			row.Error = err.Error()
		}
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if name == defaultName {
			continue
		}
		if !gotoolchain.IsBuildsDirName(name) {
			continue
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			continue
		}
		if trimBuildsDir(ctx, row, pass, filepath.Join(binDir, name), filepath.Join("bin", name)) {
			found = true
		}
	}
	if !found {
		row.Skipped = "no bin/builds directory"
	}
}

// trimBuildsDir trims one launcher build store directory into row and answers
// whether the directory existed.
func trimBuildsDir(ctx context.Context, row *StoreTrim, pass *livenessPass, dir, relPrefix string) bool {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return false
	}
	if err != nil {
		row.Error = err.Error()
		return true
	}
	published, err := publishedBuilds(dir, entries)
	if err != nil {
		row.Error = err.Error()
		return true
	}
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		size := measureEntry(row, path)
		removable, judgeErr := buildEntryRemovable(path, entry, published, pass.now)
		if judgeErr != nil {
			row.Error = judgeErr.Error()
			row.Kept++
			continue
		}
		if !removable {
			row.Kept++
			continue
		}
		if pathNamedInArgv(pass.processes, filepath.Join(relPrefix, entry.Name())) {
			row.Kept++
			continue
		}
		removeLivenessEntry(ctx, row, pass, path, size)
	}
	return true
}

// publishedBuild is one build in bin/builds that the launcher could run: its
// directory name, its commit's short hash, and when it was last written.
type publishedBuild struct {
	name     string
	sha      string
	modified time.Time
}

// publishedBuilds answers the runnable builds in bin/builds by platform ("" is
// the checkout's own), each list in name order and so oldest first. It reads
// a build the way the launcher's resolver does (ParseBuildName, RunnableBuild),
// so the newest it holds is the one the launcher runs.
func publishedBuilds(dir string, entries []fs.DirEntry) (map[string][]publishedBuild, error) {
	published := map[string][]publishedBuild{}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name, ok := gotoolchain.ParseBuildName(entry.Name())
		if !ok {
			continue
		}
		runnable, err := gotoolchain.RunnableBuild(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		if !runnable {
			continue
		}
		info, err := entry.Info()
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		published[name.Platform()] = append(published[name.Platform()], publishedBuild{
			name: entry.Name(), sha: name.Sha(), modified: info.ModTime(),
		})
	}
	return published, nil
}

// buildEntryRemovable answers whether one bin/builds entry is past what the
// launcher still needs, before the argv check. The lock is the live builder's
// (the launcher itself reclaims one whose owner died), and an entry of no
// shape the launcher writes is somebody else's, so neither is ever removable.
func buildEntryRemovable(path string, entry fs.DirEntry, published map[string][]publishedBuild, now time.Time) (bool, error) {
	name := entry.Name()
	if build, ok := gotoolchain.ParseBuildName(name); ok {
		return buildSuperseded(published[build.Platform()], name), nil
	}
	if name == gotoolchain.BuildLockEntry {
		return false, nil
	}
	if name == gotoolchain.BuildLegacyEntry {
		// The launcher runs the legacy binary only while no build of the
		// checkout's own platform exists.
		return len(published[""]) > 0, nil
	}
	if strings.HasPrefix(name, gotoolchain.BuildStagingPrefix) {
		return session.TreeIdle(path, now, buildStagingIdleAge)
	}
	if rest, found := strings.CutPrefix(name, gotoolchain.BuildFailedPrefix); found {
		return failedSuperseded(rest, entry, published)
	}
	return false, nil
}

// buildSuperseded answers whether a build is older than the newest buildsKept
// of its platform. A build-named directory the launcher could not run is not
// in the list, and is kept: it is no build this rule ranks.
func buildSuperseded(builds []publishedBuild, name string) bool {
	for index, build := range builds {
		if build.name == name {
			return index < len(builds)-buildsKept
		}
	}
	return false
}

// failedSuperseded answers whether a .failed- entry (rest is its name after
// the prefix) records something a later build replaced. A rolled-back build,
// .failed-<build name>[.<pid>], is superseded once a newer build of its
// platform landed. A HEAD that did not build, .failed-<commit>.log or
// .reported, is superseded once a build of another commit landed after it:
// HEAD has moved on, so the launcher no longer asks whether that commit was
// rejected. Both records keep the launcher from rebuilding a rejected HEAD on
// every call until then.
func failedSuperseded(rest string, entry fs.DirEntry, published map[string][]publishedBuild) (bool, error) {
	base, suffix, _ := strings.Cut(rest, ".")
	if build, ok := gotoolchain.ParseBuildName(base); ok {
		if !entry.IsDir() {
			return false, nil
		}
		builds := published[build.Platform()]
		if len(builds) == 0 {
			return false, nil
		}
		return builds[len(builds)-1].name > base, nil
	}
	if !failedRecordSuffix(suffix) {
		return false, nil
	}
	if !entry.Type().IsRegular() {
		return false, nil
	}
	info, err := entry.Info()
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for _, builds := range published {
		for _, build := range builds {
			if strings.HasPrefix(base, build.sha) {
				continue
			}
			if build.modified.After(info.ModTime()) {
				return true, nil
			}
		}
	}
	return false, nil
}

// failedRecordSuffix answers whether a .failed-<commit> file is one of the two
// records the launcher writes for a HEAD that did not build.
func failedRecordSuffix(suffix string) bool {
	return suffix == "log" || suffix == "reported"
}

// trimAgentFiles removes what agents made directly in bin/ (O-8): every entry
// that is not le's own (leOwnedBinEntry) and that nothing wrote to for a day
// and no running process names. It removes whatever else bin/ holds, so it
// relies on trimStoresScanning running it only in the Ze checkout, whose
// .gitignore ignores /bin/: in another repository bin/ holds tracked source.
func trimAgentFiles(ctx context.Context, row *StoreTrim, pass *livenessPass) {
	entries, err := os.ReadDir(row.Path)
	if errors.Is(err, fs.ErrNotExist) {
		row.Skipped = noBinDirectory
		return
	}
	if err != nil {
		row.Error = err.Error()
		return
	}
	for _, entry := range entries {
		if leOwnedBinEntry(entry.Name()) {
			continue
		}
		path := filepath.Join(row.Path, entry.Name())
		size := measureEntry(row, path)
		idle, idleErr := session.TreeIdle(path, pass.now, agentFileIdleAge)
		if idleErr != nil {
			row.Error = idleErr.Error()
			row.Kept++
			continue
		}
		if !idle {
			row.Kept++
			continue
		}
		if pathNamedInArgv(pass.processes, filepath.Join("bin", entry.Name())) {
			row.Kept++
			continue
		}
		removeLivenessEntry(ctx, row, pass, path, size)
	}
}

// leOwnedBinEntry answers whether a bin/ entry is le's or ze's, which the
// agent-files row never judges: the dispatcher bin/le and its le.new.<pid>
// while it is replaced, the named launchers bin/le-<name>/ (the launchers
// row's), the builds directories (the builds row's) and every ze binary.
func leOwnedBinEntry(name string) bool {
	if name == "le" {
		return true
	}
	if strings.HasPrefix(name, "le-") {
		return true
	}
	if strings.HasPrefix(name, "le.") {
		return true
	}
	if strings.HasPrefix(name, "ze") {
		return true
	}
	return gotoolchain.IsBuildsDirName(name)
}

// trimCommitArtifacts removes aged commit preparation files directly under
// tmp/ (`commit-*.sh`, `commit-*.index`, `commit-msg-*.txt`) once they are at
// least commitArtifactIdleAge old and no running process names them in argv.
// Regular files only: directories, symlinks, approval ledgers, and any other
// tmp/ entries are never touched.
func trimCommitArtifacts(ctx context.Context, row *StoreTrim, pass *livenessPass) {
	entries, err := os.ReadDir(row.Path)
	if errors.Is(err, fs.ErrNotExist) {
		row.Skipped = "no tmp/ directory"
		return
	}
	if err != nil {
		row.Error = err.Error()
		return
	}
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		name := entry.Name()
		if !isCommitArtifactName(name) {
			continue
		}
		path := filepath.Join(row.Path, name)
		info, infoErr := entry.Info()
		if errors.Is(infoErr, fs.ErrNotExist) {
			continue
		}
		if infoErr != nil {
			row.Error = infoErr.Error()
			row.Kept++
			continue
		}
		size := measureEntry(row, path)
		if !olderThan(info.ModTime(), pass.now, commitArtifactIdleAge) {
			row.Kept++
			continue
		}
		if pathNamedInArgv(pass.processes, filepath.Join("tmp", name)) {
			row.Kept++
			continue
		}
		removeLivenessEntry(ctx, row, pass, path, size)
	}
}

// trimExportVendor prunes stale content-addressed vendor trees under
// cache/export-vendor/ and abandoned .tmp-* staging directories while always
// keeping the most recently used vendor tree, any tree younger than
// exportVendorIdleAge, and any entry named by a running process.
func trimExportVendor(ctx context.Context, row *StoreTrim, pass *livenessPass) {
	entries, err := os.ReadDir(row.Path)
	if errors.Is(err, fs.ErrNotExist) {
		row.Skipped = "no cache/export-vendor directory"
		return
	}
	if err != nil {
		row.Error = err.Error()
		return
	}
	newest := ""
	var newestTime time.Time
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !isExportVendorTreeName(name) {
			continue
		}
		info, infoErr := entry.Info()
		if infoErr != nil {
			continue
		}
		if newest == "" || info.ModTime().After(newestTime) {
			newest = name
			newestTime = info.ModTime()
		}
	}
	for _, entry := range entries {
		name := entry.Name()
		if name == ".lock" {
			continue
		}
		if !entry.IsDir() {
			continue
		}
		isTmp := strings.HasPrefix(name, ".tmp-")
		isTree := isExportVendorTreeName(name)
		if !isTmp && !isTree {
			continue
		}
		path := filepath.Join(row.Path, name)
		info, infoErr := entry.Info()
		if errors.Is(infoErr, fs.ErrNotExist) {
			continue
		}
		if infoErr != nil {
			row.Error = infoErr.Error()
			row.Kept++
			continue
		}
		size := measureEntry(row, path)
		if isTmp {
			if !olderThan(info.ModTime(), pass.now, buildStagingIdleAge) {
				row.Kept++
				continue
			}
		} else {
			if name == newest {
				row.Kept++
				continue
			}
			if !olderThan(info.ModTime(), pass.now, exportVendorIdleAge) {
				row.Kept++
				continue
			}
		}
		if pathNamedInArgv(pass.processes, filepath.Join("export-vendor", name)) {
			row.Kept++
			continue
		}
		removeLivenessEntry(ctx, row, pass, path, size)
	}
}

func isExportVendorTreeName(name string) bool {
	if len(name) != 40 && len(name) != 64 {
		return false
	}
	for i := range len(name) {
		c := name[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// isCommitArtifactName answers whether name is a prepared commit script,
// private index, or commit message file directly under tmp/.
func isCommitArtifactName(name string) bool {
	if strings.Contains(name, "approved") {
		return false
	}
	if strings.HasPrefix(name, "commit-msg-") {
		return strings.HasSuffix(name, ".txt")
	}
	if !strings.HasPrefix(name, "commit-") {
		return false
	}
	if strings.HasSuffix(name, ".sh") {
		return true
	}
	return strings.HasSuffix(name, ".index")
}

// pathNamedInArgv answers whether a running process names a path under the
// checkout in its argv. The `le` script execs a build by its absolute path,
// and a tool is run as bin/<name> or by its absolute path, so a running one
// carries its checkout-relative path, which is what path is (A-4). The path
// must stand as whole names: bin/le-a does not match bin/le-ab, nor bin/gomu
// bin/gomu-rfc.
func pathNamedInArgv(processes []procscan.Process, path string) bool {
	for _, process := range processes {
		for _, argument := range process.Argv {
			if argumentNamesPath(argument, path) {
				return true
			}
		}
	}
	return false
}

// argumentNamesPath answers whether path occurs in one argument with no file
// name character on either side, so `-o=bin/x`, `/abs/bin/x/le` and `bin/x`
// name bin/x and `bin/x-y` or `cabin/x` do not. The scan moves one byte past
// each occurrence, so it ends within len(argument) steps.
func argumentNamesPath(argument, path string) bool {
	offset := 0
	for {
		index := strings.Index(argument[offset:], path)
		if index < 0 {
			return false
		}
		start := offset + index
		end := start + len(path)
		if nameBoundary(argument, start-1) {
			if nameBoundary(argument, end) {
				return true
			}
		}
		offset = start + 1
	}
}

// nameBoundary answers whether the byte at index ends a file name: the edge of
// the argument, or a byte no file name here is spelled with (a separator, `=`,
// a colon).
func nameBoundary(argument string, index int) bool {
	if index < 0 {
		return true
	}
	if index >= len(argument) {
		return true
	}
	return !fileNameCharacter(argument[index])
}

// fileNameCharacter answers whether a byte can be part of a bin/ entry's name:
// a letter, a digit, a hyphen, an underscore or a dot.
func fileNameCharacter(character byte) bool {
	switch {
	case character >= 'a' && character <= 'z':
		return true
	case character >= 'A' && character <= 'Z':
		return true
	case character >= '0' && character <= '9':
		return true
	}
	return character == '-' || character == '_' || character == '.'
}

// trimSessions removes each session directory Reap's rules would remove (their
// judgement already requires the whole tree idle for session.IdleAge), and answers the directories left
// standing, which the testbin pass walks. When no directory could be listed
// it answers why instead, so the testbin row says so rather than reporting an
// empty store it never looked at. Every directory whose tree cannot be walked
// is kept and named in the row's error (unwalkableSummary), ahead of any
// other error: its owner cannot be judged, and nothing else would say why the
// store did not shrink.
func trimSessions(ctx context.Context, row *StoreTrim, pass *livenessPass) ([]string, string) {
	judgement, err := pass.judge(pass.processes)
	if err != nil {
		row.Error = err.Error()
		return nil, "the session directories could not be judged, so none was walked: " + row.Error
	}
	if judgement.MissingRoot {
		row.Skipped = noSessionRoot
		return nil, noSessionRoot
	}
	if judgement.Notice != "" {
		row.Skipped = judgement.Notice
		return judgement.Dirs, ""
	}
	dead := make(map[string]bool, len(judgement.Dead))
	for _, dir := range judgement.Dead {
		dead[dir] = true
	}
	unwalkable := map[string]string{}
	for _, undecided := range judgement.Undecided {
		if undecided.Cause == session.UndecidedUnwalkable {
			unwalkable[undecided.Path] = undecided.Reason
		}
	}
	kept := make([]string, 0, len(judgement.Dirs))
	var unwalked []string
	for _, dir := range judgement.Dirs {
		errorBefore := row.Error
		size := measureEntry(row, dir)
		if !dead[dir] {
			if reason, found := unwalkable[dir]; found {
				// The measurement failed on the same tree the judgement could
				// not walk, so the summary below says it once, with the reason.
				row.Error = errorBefore
				unwalked = append(unwalked, dir+": "+reason)
			}
			row.Kept++
			kept = append(kept, dir)
			continue
		}
		_, statErr := os.Lstat(dir)
		if errors.Is(statErr, fs.ErrNotExist) {
			continue
		}
		if statErr != nil {
			row.Error = statErr.Error()
			kept = append(kept, dir)
			continue
		}
		// A dead directory is already idle: the judgement calls a session
		// dead only when nothing in its tree was written for session.IdleAge,
		// because its proof cannot see a harness session that took its
		// identity from the environment.
		if !removeLivenessEntry(ctx, row, pass, dir, size) {
			kept = append(kept, dir)
		}
	}
	if len(unwalked) > 0 {
		summary := unwalkableSummary(unwalked)
		if row.Error != "" {
			summary += "; " + row.Error
		}
		row.Error = summary
	}
	return kept, ""
}

// unwalkableNamed is how many unwalkable directories the sessions row names
// before it counts the rest, so a checkout full of them keeps the row short.
const unwalkableNamed = 3

// unwalkableSummary answers the sessions row's error for the directories it
// kept because their tree cannot be walked: the first unwalkableNamed, each
// with the judgement's reason, and a count of the rest.
func unwalkableSummary(unwalked []string) string {
	noun := "directories"
	if len(unwalked) == 1 {
		noun = "directory"
	}
	named := unwalked[:min(len(unwalked), unwalkableNamed)]
	summary := "kept " + strconv.Itoa(len(unwalked)) + " session " + noun +
		" whose owner cannot be judged: " + strings.Join(named, "; ")
	if rest := len(unwalked) - len(named); rest > 0 {
		summary += "; and " + strconv.Itoa(rest) + " more"
	}
	return summary
}

// trimTestbins removes each testbin-pid-<pid>-<label>/ in a kept session
// directory, or in its scratch/ directory where the functional runner builds
// it, whose run is over: the pid is not running, or the process running under
// it started after the testbin was made. A testbin-<suffix>/ (an explicit
// ze.suffix) never matches the prefix, and leaves only with its session.
func trimTestbins(ctx context.Context, row *StoreTrim, sessionDirs []string, pass *livenessPass) {
	for _, sessionDir := range sessionDirs {
		for _, parent := range []string{sessionDir, filepath.Join(sessionDir, scratchSubdir)} {
			entries, err := os.ReadDir(parent)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				row.Error = err.Error()
				continue
			}
			for _, entry := range entries {
				pid, ok := testbinPID(entry.Name())
				if !ok {
					continue
				}
				trimTestbin(ctx, row, pass, filepath.Join(parent, entry.Name()), pid)
			}
		}
	}
}

// trimTestbin judges one testbin directory and removes it when its run is
// over and it is older than testbinIdleAge.
func trimTestbin(ctx context.Context, row *StoreTrim, pass *livenessPass, dir string, pid int) {
	info, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	if err != nil {
		row.Error = err.Error()
		return
	}
	if !info.IsDir() {
		return
	}
	size := measureEntry(row, dir)
	if !olderThan(info.ModTime(), pass.now, testbinIdleAge) {
		row.Kept++
		return
	}
	if testbinOwned(pass, pid, info.ModTime()) {
		row.Kept++
		return
	}
	removeLivenessEntry(ctx, row, pass, dir, size)
}

// testbinPID answers the pid a testbin-pid-<pid>-<label> name carries.
func testbinPID(name string) (int, bool) {
	rest, found := strings.CutPrefix(name, testbinPIDPrefix)
	if !found {
		return 0, false
	}
	digits, label, found := strings.Cut(rest, "-")
	if !found {
		return 0, false
	}
	if label == "" {
		return 0, false
	}
	pid, err := strconv.Atoi(digits)
	if err != nil {
		return 0, false
	}
	if pid <= 0 {
		return 0, false
	}
	return pid, true
}

// testbinOwned answers whether the process running under pid can be the run
// that made a testbin at made. A start time nobody can measure is ownership:
// the testbin is kept rather than removed under a run.
func testbinOwned(pass *livenessPass, pid int, made time.Time) bool {
	for _, process := range pass.processes {
		if process.PID != pid {
			continue
		}
		started := process.StartedAt
		if started.IsZero() {
			started = pass.startedAt(pid)
		}
		if started.IsZero() {
			return true
		}
		return !started.After(made.Add(startSlack))
	}
	return false
}

// testTempRow answers the test temp row, untouched: the base every Go command
// le starts keeps its temporary directories under (gotoolchain.TestTempDir),
// <cache home>/zt, or a skip that says why this user has none. It creates
// nothing.
func testTempRow() StoreTrim {
	row := StoreTrim{Name: testTempStore}
	cacheHome, err := gotoolchain.UserCacheHome()
	if err != nil {
		row.Skipped = err.Error()
		return row
	}
	base, err := gotoolchain.TestTempBase(cacheHome)
	if err != nil {
		row.Skipped = err.Error()
		return row
	}
	row.Path = base
	return row
}

// trimTestTemp removes each entry under the test temp base older than its
// floor: goBuildIdleAge for a go-build* work directory, or less when every
// running build is younger than it (cacheFloorNow), and testTempIdleAge for
// anything else, a t.TempDir() parent above all. No session owns an entry:
// the base is per user and shared by every checkout and session, so age
// judges it, and a run still writing an entry is younger than the floor. A
// work directory needs one proof more, because a program can execute from it
// long after the last write: no running process names it (workDirInUse).
//
// That proof needs the host's process table. A pass that could not read it,
// inside a guest or a container or after a failed scan, removes nothing: the
// row says why (processesUnseen), as every other liveness row does.
//
// A killed permission test leaves a directory it chmodded to 0o000 or 0o500,
// which no walk can measure and RemoveAll cannot empty. An old entry is first
// opened back to its owner (openTestTempEntry); a young one that cannot be
// measured is contention, a run still holding it, never the row's error.
func trimTestTemp(ctx context.Context, row *StoreTrim, pass *livenessPass) {
	trimTempEntries(ctx, row, pass, false)
}

// trimTempEntries is the judgement of one temp directory. shared says other
// programs keep files in it (trimFallbackTemp): only the work directories of
// go commands this user owns are then judged, and everything else there is
// neither touched nor counted.
func trimTempEntries(ctx context.Context, row *StoreTrim, pass *livenessPass, shared bool) {
	if row.Skipped != "" {
		return
	}
	skipped, failed := pass.processesUnseen()
	if skipped != "" {
		row.Skipped = skipped
		return
	}
	if failed != "" {
		row.Error = failed
		return
	}
	entries, err := os.ReadDir(row.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	if err != nil {
		row.Error = err.Error()
		return
	}
	for _, entry := range entries {
		path := filepath.Join(row.Path, entry.Name())
		info, err := os.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			row.Error = err.Error()
			continue
		}
		if shared && !goWorkDirOwned(info) {
			continue
		}
		floor := testTempIdleAge
		workDir := strings.HasPrefix(entry.Name(), goBuildPrefix)
		if workDir {
			floor = goBuildIdleAge
			if pass.workDirAge != 0 {
				floor = pass.workDirAge
			}
		}
		old := olderThan(info.ModTime(), pass.now, floor)
		if old && workDir {
			// A work directory a process still runs from is held like a young
			// one: measured, kept, and never opened or removed.
			if shared {
				// A GOTMPDIR can itself be a link, so a process may name the
				// directory under another parent: the name alone, which go
				// picks at random, is the wider and safer match.
				old = !pathNamedInArgv(pass.processes, entry.Name())
			} else {
				old = !workDirInUse(pass.processes, row.Path, entry.Name())
			}
		}
		if old {
			if err := openTestTempEntry(path); err != nil {
				// The error names a chown: of the whole base when it is le's, and
				// of this one entry when other programs keep files beside it.
				refused := row.Path
				if shared {
					refused = path
				}
				row.Error = testTempOpenFailure(err, refused)
				row.Kept++
				continue
			}
		}
		size, err := treeBytes(path)
		switch {
		case err == nil:
		case !old && errors.Is(err, fs.ErrPermission):
			row.Contended = path
		default:
			row.Error = err.Error()
		}
		row.SizeBefore += size
		row.SizeAfter += size
		if !old {
			row.Kept++
			continue
		}
		removeLivenessEntry(ctx, row, pass, path, size)
	}
}

// workDirInUse answers whether a running process names the go-build work
// directory name under base in its argv. A test binary and a `go run` program
// are started by their path inside the work directory, and a compiler, a
// linker or a vet tool is handed files in it, so each carries the directory in
// its argv for as long as it runs.
//
// The directory is matched as <base's last element>/<name> (zt/go-build123),
// with pathNamedInArgv's whole-name rule, and not by its full path: a cache
// home reached through a link is spelled two ways, as /var and /private/var
// are on macOS.
// The go command picks the number at random, so the two elements name one
// directory on this host; a chance match in another base only keeps an entry
// until the next trim.
func workDirInUse(processes []procscan.Process, base, name string) bool {
	return pathNamedInArgv(processes, filepath.Join(filepath.Base(base), name))
}

// testTempOpenFailure answers the row error for an old entry that cannot be
// opened. A permission refusal there is an entry this user does not own, which
// a `sudo -E` test run leaves as root's, so the error names the chown that
// gives the base back; any other failure is reported as it is.
func testTempOpenFailure(err error, base string) string {
	if errors.Is(err, fs.ErrPermission) {
		return err.Error() + "; sudo chown -R $USER " + base
	}
	return err.Error()
}

// openTestTempEntry gives every directory under path, path included, back
// to its owner (0700), so a walk can measure it and RemoveAll can empty it.
// WalkDir visits a directory before it reads it, so a 0o000 directory is
// opened before the walk needs to enter it. It follows no symbolic link.
func openTestTempEntry(path string) error {
	return filepath.WalkDir(path, func(walked string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			return nil
		}
		return os.Chmod(walked, 0o700) //nolint:gosec // a directory needs its search bit to be walked and emptied; owner only
	})
}

// olderThan answers whether a modification time is at least age before now.
// A time in the future is never old.
func olderThan(modified, now time.Time, age time.Duration) bool {
	return now.Sub(modified) >= age
}

// measureEntry adds one entry's allocated size to the row's size before and
// after, and answers it so a removal can take it off the size after. A size
// that cannot be measured is the row's error, and the entry is still judged:
// the size is the report's, never the rule's.
func measureEntry(row *StoreTrim, path string) int64 {
	size, err := treeBytes(path)
	if err != nil {
		row.Error = err.Error()
	}
	row.SizeBefore += size
	row.SizeAfter += size
	return size
}

// removeLivenessEntry removes one judged directory and answers whether it is
// gone. A peer that already removed it is gone but not counted as removed by
// this run, the rule removeOldest follows for a cache entry; a writer adding files
// while it goes is contention, kept for the next trim; the trim's deadline
// stops every removal.
func removeLivenessEntry(ctx context.Context, row *StoreTrim, pass *livenessPass, path string, size int64) bool {
	if err := ctx.Err(); err != nil {
		row.Error = err.Error()
		row.Kept++
		return false
	}
	err := pass.remove(path)
	switch {
	case err == nil:
		row.EntriesRemoved++
		row.SizeAfter -= size
		return true
	case errors.Is(err, fs.ErrNotExist):
		row.SizeAfter -= size
		return true
	case isWriterRace(err):
		row.Contended = path
		row.Kept++
		return false
	default:
		row.Error = err.Error()
		row.Kept++
		return false
	}
}
