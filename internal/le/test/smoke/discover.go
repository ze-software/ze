// Design: docs/functional-tests.md -- registry-driven smoke fixture discovery and validation
// Related: types.go -- PluginEntry, CheckReport, FixtureDirectives
// Related: check_test.go -- AC-1 and AC-2 unit coverage
package testsmoke

import (
	"cmp"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"time"

	pluginreg "github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

const (
	modulePath = "github.com/ze-software/ze"

	fixtureSubdir = "testdata"
	fixtureFile   = "smoke.ci"

	directiveOptOut    = "# smoke-opt-out:"
	directiveHold      = "# smoke-hold:"
	directiveNoCombine = "# smoke-no-combine:"

	// MinHoldTime is the shortest valid smoke hold duration so background
	// plugin timers have a chance to fire.
	MinHoldTime = 1 * time.Second
	// DefaultHoldTime is the default hold window after a plugin reaches Running.
	DefaultHoldTime = 3 * time.Second
	// DefaultCaseBudget is the default per-case execution timeout.
	DefaultCaseBudget = 60 * time.Second
	// DefaultStopBound is the maximum grace granted for clean SIGTERM exit.
	DefaultStopBound = 10 * time.Second
)

// DiscoverPlugins enumerates every compiled-in plugin registered in
// pluginreg.All(), resolving each plugin's package directory relative to root
// from its RunEngine function PC. Entries are returned sorted by Name.
func DiscoverPlugins(root string) ([]PluginEntry, error) {
	if strings.TrimSpace(root) == "" {
		return nil, opererr.New(
			"cannot discover smoke plugins with an empty checkout root",
			"plugin package directories are resolved relative to the Ze checkout root",
			"run ./le test smoke check from inside the Ze repository checkout",
		)
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, opererr.Wrap(err,
			"cannot resolve checkout root "+root,
			"plugin package directories require an absolute checkout path",
			"run ./le test smoke check from inside the Ze repository checkout",
		)
	}

	regs := pluginreg.All()
	entries := make([]PluginEntry, 0, len(regs))
	for _, reg := range regs {
		pkgPath, pkgDir, resolveErr := resolvePluginPackage(absRoot, reg)
		if resolveErr != nil {
			return nil, resolveErr
		}
		entries = append(entries, PluginEntry{
			Name:              reg.Name,
			PackagePath:       pkgPath,
			PackageDir:        pkgDir,
			RunsInProcessOnly: reg.RunsInProcessOnly,
		})
	}
	slices.SortFunc(entries, func(a, b PluginEntry) int {
		return cmp.Compare(a.Name, b.Name)
	})
	return entries, nil
}

// resolvePluginPackage derives a registration's Go import path and on-disk
// directory from reg.RunEngine's compile-time source path.
func resolvePluginPackage(absRoot string, reg *pluginreg.Registration) (pkgPath, pkgDir string, err error) {
	if reg == nil {
		return "", "", opererr.New(
			"encountered nil plugin registration during smoke discovery",
			"every registered plugin must provide a non-nil registration",
			"inspect plugin init() registrations",
		)
	}
	if reg.RunEngine == nil {
		return "", "", opererr.New(
			"plugin "+reg.Name+" has a nil RunEngine function",
			"smoke discovery resolves each plugin's package directory from RunEngine",
			"register a non-nil RunEngine in plugin "+reg.Name,
		)
	}

	fn := runtime.FuncForPC(reflect.ValueOf(reg.RunEngine).Pointer())
	if fn == nil {
		return "", "", opererr.New(
			"cannot resolve RunEngine symbol for plugin "+reg.Name,
			"runtime symbol metadata is required to locate the plugin's Go package directory",
			"rebuild ./le without stripping debug line tables",
		)
	}
	file, _ := fn.FileLine(fn.Entry())
	dir := filepath.Dir(file)

	if filepath.IsAbs(dir) {
		rel, relErr := filepath.Rel(absRoot, dir)
		if relErr == nil {
			if !strings.HasPrefix(rel, "..") {
				return joinModulePath(rel), filepath.Join(absRoot, rel), nil
			}
		}
	}

	slashDir := filepath.ToSlash(dir)
	if trimmed, ok := strings.CutPrefix(slashDir, modulePath+"/"); ok {
		rel := filepath.FromSlash(trimmed)
		return joinModulePath(rel), filepath.Join(absRoot, rel), nil
	}

	// Handle builds where file came from another checkout path containing /internal/ or /pkg/.
	for _, anchor := range []string{"/internal/", "/pkg/", "/cmd/"} {
		idx := strings.Index(slashDir, anchor)
		if idx < 0 {
			continue
		}
		trimmed := slashDir[idx+1:]
		rel := filepath.FromSlash(trimmed)
		return joinModulePath(rel), filepath.Join(absRoot, rel), nil
	}

	return "", "", opererr.New(
		"cannot map plugin "+reg.Name+" source file "+file+" into checkout "+absRoot,
		"the plugin's RunEngine file path lies outside the repository root",
		"rebuild ./le from this checkout with ./le --name session test smoke check",
	)
}

func joinModulePath(rel string) string {
	slashed := filepath.ToSlash(rel)
	if slashed == "." {
		return modulePath
	}
	if slashed == "" {
		return modulePath
	}
	var tb textbuf.Buffer
	return tb.Str(modulePath).Byte('/').Str(slashed).String()
}

// FixturePath returns the canonical `<PackageDir>/testdata/smoke.ci` path for entry.
func FixturePath(entry PluginEntry) string {
	return filepath.Join(entry.PackageDir, fixtureSubdir, fixtureFile)
}

// CheckFixtures verifies that every entry carries `<PackageDir>/testdata/smoke.ci`
// and that every `# smoke-opt-out:`, `# smoke-hold:`, and `# smoke-no-combine:`
// directive is valid. When entries is nil, CheckFixtures discovers all compiled
// registrations from pluginreg.All().
func CheckFixtures(entries []PluginEntry) (CheckReport, error) {
	if entries == nil {
		root, err := lepath.Root()
		if err != nil {
			return CheckReport{}, err
		}
		discovered, err := DiscoverPlugins(root)
		if err != nil {
			return CheckReport{}, err
		}
		entries = discovered
	}

	report := CheckReport{
		Checked: len(entries),
	}
	for _, entry := range entries {
		expected := FixturePath(entry)
		data, err := os.ReadFile(expected) //nolint:gosec // expected path comes from validated registry package dir
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				report.Missing = append(report.Missing, MissingFixture{
					Plugin:       entry.Name,
					PackagePath:  entry.PackagePath,
					ExpectedPath: expected,
				})
				continue
			}
			return CheckReport{}, opererr.Wrap(err,
				"cannot read smoke fixture "+expected+" for plugin "+entry.Name,
				"smoke check refuses unreadable fixtures rather than treating them as missing",
				"fix permissions on "+expected+" and re-run ./le test smoke check",
			)
		}

		_, issues := ParseFixtureDirectives(string(data))
		for _, issue := range issues {
			report.InvalidOptOuts = append(report.InvalidOptOuts, InvalidOptOut{
				Plugin:      entry.Name,
				FixturePath: expected,
				Reason:      issue,
			})
		}
	}

	report.OK = len(report.Missing) == 0 && len(report.InvalidOptOuts) == 0
	return report, nil
}

// ParseFixtureDirectives extracts `# smoke-opt-out:`, `# smoke-hold:`, and
// `# smoke-no-combine:` comment directives outside embedded tmpfs=/stdin= blocks.
// Invalid directives are returned as human-readable diagnostic strings.
func ParseFixtureDirectives(content string) (FixtureDirectives, []string) {
	var (
		dirs        FixtureDirectives
		issues      []string
		terminator  string
		inBlockBody bool
	)

	for rawLine := range strings.SplitSeq(content, "\n") {
		line := strings.TrimSuffix(rawLine, "\r")
		if inBlockBody {
			if line == terminator {
				inBlockBody = false
				terminator = ""
			}
			continue
		}

		trimmed := strings.TrimSpace(line)
		if term := blockTerminator(trimmed); term != "" {
			inBlockBody = true
			terminator = term
			continue
		}

		if after, ok := strings.CutPrefix(trimmed, directiveOptOut); ok {
			reason := strings.TrimSpace(after)
			dirs.OptOut = true
			if reason == "" {
				issues = append(issues, "# smoke-opt-out: requires a non-empty reason")
			} else {
				dirs.OptOutReason = reason
			}
			continue
		}

		if after, ok := strings.CutPrefix(trimmed, directiveNoCombine); ok {
			reason := strings.TrimSpace(after)
			dirs.NoCombine = true
			if reason == "" {
				issues = append(issues, "# smoke-no-combine: requires a non-empty reason")
			} else {
				dirs.NoCombineReason = reason
			}
			continue
		}

		if after, ok := strings.CutPrefix(trimmed, directiveHold); ok {
			raw := strings.TrimSpace(after)
			dirs.HasHold = true
			dirs.HoldRaw = raw
			if raw == "" {
				issues = append(issues, "# smoke-hold: requires a Go duration (for example 3s)")
				continue
			}
			parsed, err := time.ParseDuration(raw)
			if err != nil {
				var tb textbuf.Buffer
				tb.Str("# smoke-hold: invalid duration ").Quoted(raw).Str(": ").Err(err)
				issues = append(issues, tb.String())
				continue
			}
			dirs.Hold = parsed
		}
	}

	return dirs, issues
}

// blockTerminator returns the terminator token of a multi-line tmpfs= or stdin=
// header line, or empty string if the line does not open a multi-line block.
func blockTerminator(trimmed string) string {
	isTmpfs := strings.HasPrefix(trimmed, "tmpfs=")
	isStdin := strings.HasPrefix(trimmed, "stdin=")
	if !isTmpfs {
		if !isStdin {
			return ""
		}
	}
	for part := range strings.SplitSeq(trimmed, ":") {
		if term, ok := strings.CutPrefix(part, "terminator="); ok {
			return term
		}
	}
	return ""
}

// ValidateHoldTime verifies that hold lies within [MinHoldTime, caseBudget - stopBound].
func ValidateHoldTime(hold, caseBudget, stopBound time.Duration) error {
	if caseBudget <= stopBound {
		var what textbuf.Buffer
		what.Str("smoke case budget ").Str(caseBudget.String()).
			Str(" must exceed stop bound ").Str(stopBound.String())
		return opererr.New(
			what.String(),
			"a case budget that does not exceed the stop bound leaves no room to hold and stop the daemon cleanly",
			"increase option=timeout:value=<duration> above the stop bound plus hold time",
		)
	}

	maxHold := caseBudget - stopBound
	if hold < MinHoldTime {
		var what textbuf.Buffer
		what.Str("smoke hold time ").Str(hold.String()).
			Str(" is below the minimum ").Str(MinHoldTime.String())
		var fix textbuf.Buffer
		fix.Str("set # smoke-hold: to a duration between ").Str(MinHoldTime.String()).
			Str(" and ").Str(maxHold.String())
		return opererr.New(
			what.String(),
			"a hold window shorter than 1s does not allow background plugin workers and timers to run",
			fix.String(),
		)
	}

	if hold > maxHold {
		var what textbuf.Buffer
		what.Str("smoke hold time ").Str(hold.String()).
			Str(" exceeds maximum ").Str(maxHold.String()).
			Str(" (case budget ").Str(caseBudget.String()).
			Str(" minus stop bound ").Str(stopBound.String()).Byte(')')
		var fix textbuf.Buffer
		fix.Str("set # smoke-hold: to a duration between ").Str(MinHoldTime.String()).
			Str(" and ").Str(maxHold.String())
		return opererr.New(
			what.String(),
			"a hold window above case budget minus stop bound starves clean SIGTERM shutdown",
			fix.String(),
		)
	}

	return nil
}
