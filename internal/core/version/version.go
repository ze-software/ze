// Design: (none -- new package)

// Package version provides build and VCS version information for ze.
//
// The release version and build date are set via ldflags at build time.
// VCS revision, modification status, Go version, and build settings are
// read from debug.ReadBuildInfo() which Go 1.18+ populates automatically.
//
// Reference: https://michael.stapelberg.ch/posts/2026-04-05-stamp-it-all-programs-must-report-their-version/
package version

import (
	"cmp"
	"encoding/json"
	"os"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	unknownValue  = "unknown"
	commitLenMax  = 12
	maxDayCounter = 999
	baseYear      = 2000

	releaseFormHint = "YY.MM.DD or YY.MM.DD.N"
	releaseFormWhy  = "Ze releases use a two-digit year (00-99), two-digit calendar month (01-12), two-digit calendar day, and optional dot-separated same-day counter (1-999)"
	releaseFormFix  = "use a valid calendar version in YY.MM.DD or YY.MM.DD.N form (for example 26.09.28 or 26.09.28.1)"
)

var (
	mu        sync.RWMutex
	release   = "dev"
	buildDate = unknownValue
	commit    = ""
)

// Stamp stores the release version and build date (called from main via ldflags).
// Safe for concurrent use.
func Stamp(v, d string) {
	mu.Lock()
	release = v
	buildDate = d
	mu.Unlock()
}

// SetCommit stores the VCS commit hash stamped at build time (called from main
// via -X main.commit). Values longer than 12 characters are truncated to 12.
// Passing "" or "unknown" clears the stamped commit so callers fall back to
// debug.ReadBuildInfo's vcs.revision. Safe for concurrent use.
func SetCommit(c string) {
	c = strings.TrimSpace(c)
	if c == unknownValue {
		c = ""
	}
	if len(c) > commitLenMax {
		c = c[:commitLenMax]
	}
	mu.Lock()
	commit = c
	mu.Unlock()
}

// info holds parsed VCS and build metadata from debug.ReadBuildInfo.
type info struct {
	commit   string // short git commit hash
	modified bool   // working tree was dirty at build time
	vcsTime  string // commit timestamp
	goVer    string // Go version
	cgo      string // CGO_ENABLED value
}

// readInfo extracts build info once.
var readInfo = sync.OnceValue(func() info {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return info{goVer: runtime.Version()}
	}
	i := info{goVer: bi.GoVersion}
	for _, s := range bi.Settings {
		switch s.Key {
		case "vcs.revision":
			i.commit = s.Value
			if len(i.commit) > commitLenMax {
				i.commit = i.commit[:commitLenMax]
			}
		case "vcs.modified":
			i.modified = s.Value == "true"
		case "vcs.time":
			i.vcsTime = s.Value
		case "CGO_ENABLED":
			i.cgo = s.Value
		}
	}
	return i
})

func resolvedCommit(i info) (string, bool) {
	mu.RLock()
	c := commit
	mu.RUnlock()
	if c != "" {
		return c, false
	}
	return i.commit, i.modified
}

// Release returns the stamped release version string. Safe for concurrent use.
func Release() string {
	mu.RLock()
	defer mu.RUnlock()
	return release
}

// BuildDate returns the stamped build timestamp string. Safe for concurrent use.
func BuildDate() string {
	mu.RLock()
	defer mu.RUnlock()
	return buildDate
}

// Commit returns the 12-character VCS commit hash, preferring the value
// stamped at build time via SetCommit over debug.ReadBuildInfo's vcs.revision.
// Returns "unknown" when neither is set. Safe for concurrent use.
func Commit() string {
	rev, _ := resolvedCommit(readInfo())
	if rev == "" {
		return unknownValue
	}
	return rev
}

// Flavor returns the compiled-in build flavor ("distro", "appliance", or "dev").
func Flavor() string {
	return buildFlavor
}

// Answer is the one producer of `show version`: Extended when extended, else
// Short. The no-daemon route (`ze show version`, `ze --version`) prints it and
// the daemon RPC (ze-cmd:show-version) answers it, so both report alike.
func Answer(extended bool) string {
	if extended {
		return Extended()
	}
	return Short()
}

// Short returns the single-line version string: "ze 26.04.05 (built 2026-04-05T...)"
// when no commit was stamped via SetCommit, or
// "ze 26.04.05 abcdef012345 (built 2026-04-05T...)" when a commit was stamped.
func Short() string {
	mu.RLock()
	v, c, d := release, commit, buildDate
	mu.RUnlock()
	var tb textbuf.Buffer
	tb.Str("ze ").Str(v)
	if c != "" {
		tb.Byte(' ').Str(c)
	}
	return tb.Str(" (built ").Str(d).Byte(')').String()
}

// Extended returns multi-line version details including VCS and build metadata.
func Extended() string {
	i := readInfo()
	rev, mod := resolvedCommit(i)

	var b textbuf.Buffer
	b.Str(Short()).Byte('\n')
	if rev != "" {
		b.Str("  commit:   ").Str(rev)
		if mod {
			b.Str(" (modified)")
		}
		b.Byte('\n')
	}
	if i.vcsTime != "" {
		b.Str("  vcs-time: ").Str(i.vcsTime).Byte('\n')
	}
	b.Str("  go:       ").Str(i.goVer).Byte('\n')
	b.Str("  os/arch:  ").Str(runtime.GOOS).Byte('/').Str(runtime.GOARCH)
	if i.cgo != "" {
		cgoLabel := "disabled"
		if i.cgo == "1" {
			cgoLabel = "enabled"
		}
		b.Byte('\n').Str("  cgo:      ").Str(cgoLabel)
	}
	if img, ok := readImageManifest(); ok {
		b.Byte('\n').Str("  image:    ").Str(img.Image)
		if img.Timestamp != "" {
			b.Str(" (built ").Str(img.Timestamp).Byte(')')
		}
		if img.Appliance != "" {
			b.Byte('\n').Str("  appliance:").Byte(' ').Str(img.Appliance)
		}
		if img.SHA256 != "" {
			b.Byte('\n').Str("  img-sha:  ").Str(img.SHA256)
		}
	}
	return b.String()
}

// imageManifestPath is where `ze appliance build` bakes the build manifest into
// the image (/perm/ze/build.json). Overridable in tests.
var imageManifestPath = "/perm/ze/build.json"

// ImageInfo mirrors the appliance build manifest fields that ze reports at
// runtime. It is duplicated here (rather than importing internal/appliance) so
// this leaf package stays dependency-free; JSON tags MUST match
// appliance.BuildManifest.
type ImageInfo struct {
	Appliance string `json:"appliance"`
	Timestamp string `json:"timestamp"`
	ZeVersion string `json:"ze-version"`
	Arch      string `json:"arch"`
	Image     string `json:"image"`
	SHA256    string `json:"image-sha256"`
}

// Identity holds structured build and appliance provenance for machine-readable
// diagnostics such as `show system triage`.
type Identity struct {
	Release   string     `json:"release"`
	BuildDate string     `json:"build-date"`
	Commit    string     `json:"commit,omitempty"`
	Modified  bool       `json:"modified,omitempty"`
	VCSTime   string     `json:"vcs-time,omitempty"`
	Go        string     `json:"go"`
	OS        string     `json:"os"`
	Arch      string     `json:"arch"`
	CGO       string     `json:"cgo,omitempty"`
	Image     *ImageInfo `json:"image,omitempty"`
}

// BuildIdentity returns the running binary's structured build provenance,
// reading stamped release metadata, Go build info, and any baked appliance
// manifest. Safe for concurrent use.
func BuildIdentity() Identity {
	mu.RLock()
	v, d := release, buildDate
	mu.RUnlock()
	i := readInfo()
	rev, mod := resolvedCommit(i)

	id := Identity{
		Release:   v,
		BuildDate: d,
		Commit:    rev,
		Modified:  mod,
		VCSTime:   i.vcsTime,
		Go:        i.goVer,
		OS:        runtime.GOOS,
		Arch:      runtime.GOARCH,
	}
	if i.cgo != "" {
		id.CGO = "disabled"
		if i.cgo == "1" {
			id.CGO = "enabled"
		}
	}
	if img, ok := readImageManifest(); ok {
		id.Image = &img
	}
	return id
}

// readImageManifest loads the build manifest baked into the running image, if
// any. Returns ok=false on a dev box (no /perm) or a malformed/empty manifest.
func readImageManifest() (ImageInfo, bool) {
	return ReadManifestFile(imageManifestPath)
}

// ReadManifestFile loads an appliance build manifest from path. Returns
// ok=false when the file is missing, malformed, or carries no identity. Shared
// by the version command (baked /perm manifest) and the install server (the
// build.json next to the image it serves).
func ReadManifestFile(path string) (ImageInfo, bool) {
	data, err := os.ReadFile(path) //nolint:gosec // caller-controlled manifest path
	if err != nil {
		return ImageInfo{}, false
	}
	var m ImageInfo
	if err := json.Unmarshal(data, &m); err != nil {
		return ImageInfo{}, false
	}
	if m.Image == "" && m.Timestamp == "" {
		return ImageInfo{}, false
	}
	return m, true
}

// ParsedRelease is a validated Ze CalVer release in YY.MM.DD or YY.MM.DD.N form.
// Its zero value is invalid; construct only through ParseRelease.
type ParsedRelease struct {
	year    int
	month   int
	day     int
	counter int
}

// Year returns the two-digit calendar year (0..99, representing 2000..2099).
func (r ParsedRelease) Year() int { return r.year }

// Month returns the calendar month (1..12).
func (r ParsedRelease) Month() int { return r.month }

// Day returns the calendar day of the month (1..daysInMonth).
func (r ParsedRelease) Day() int { return r.day }

// Counter returns the optional same-day counter (0 when absent, 1..999 when present).
func (r ParsedRelease) Counter() int { return r.counter }

// Compare orders r against other numerically by year, month, day, then counter
// (an absent counter sorts before .1).
func (r ParsedRelease) Compare(other ParsedRelease) int {
	return cmp.Or(
		cmp.Compare(r.year, other.year),
		cmp.Compare(r.month, other.month),
		cmp.Compare(r.day, other.day),
		cmp.Compare(r.counter, other.counter),
	)
}

// String formats r as YY.MM.DD or YY.MM.DD.N.
func (r ParsedRelease) String() string {
	var tb textbuf.Buffer
	writeTwoDigits(&tb, r.year)
	tb.Byte('.')
	writeTwoDigits(&tb, r.month)
	tb.Byte('.')
	writeTwoDigits(&tb, r.day)
	if r.counter > 0 {
		tb.Byte('.').Int(int64(r.counter))
	}
	return tb.String()
}

func writeTwoDigits(tb *textbuf.Buffer, n int) {
	if n < 10 {
		tb.Byte('0')
	}
	tb.Int(int64(n))
}

// ParseRelease parses a strict Ze CalVer release string in YY.MM.DD or
// YY.MM.DD.N form, enforcing two-digit year (00-99, interpreted as 2000-2099),
// calendar month (01-12), calendar day (01 through the actual last day of that
// month including leap years), and an optional same-day counter (1-999 with no
// leading zero). Invalid inputs return an operator error naming the expected form.
func ParseRelease(v string) (ParsedRelease, error) {
	if len(v) < 8 {
		return ParsedRelease{}, invalidReleaseError(v, "")
	}
	if v[2] != '.' {
		return ParsedRelease{}, invalidReleaseError(v, "")
	}
	if v[5] != '.' {
		return ParsedRelease{}, invalidReleaseError(v, "")
	}
	year, ok := parseTwoDigits(v[0:2])
	if !ok {
		return ParsedRelease{}, invalidReleaseError(v, "year must be two ASCII digits 00-99")
	}
	month, ok := parseTwoDigits(v[3:5])
	if !ok {
		return ParsedRelease{}, invalidReleaseError(v, "month must be two ASCII digits 01-12")
	}
	if month < 1 {
		return ParsedRelease{}, invalidReleaseError(v, "month must be 01-12")
	}
	if month > 12 {
		return ParsedRelease{}, invalidReleaseError(v, "month must be 01-12")
	}
	day, ok := parseTwoDigits(v[6:8])
	if !ok {
		return ParsedRelease{}, invalidReleaseError(v, "day must be two ASCII digits")
	}
	maxDay := daysInMonth(baseYear+year, month)
	if day < 1 {
		return ParsedRelease{}, invalidReleaseError(v, "day must be 01-"+strconv.Itoa(maxDay)+" for that month")
	}
	if day > maxDay {
		return ParsedRelease{}, invalidReleaseError(v, "day must be 01-"+strconv.Itoa(maxDay)+" for that month")
	}
	if len(v) == 8 {
		return ParsedRelease{year: year, month: month, day: day}, nil
	}
	if v[8] != '.' {
		return ParsedRelease{}, invalidReleaseError(v, "")
	}
	counter, ok := parseDayCounter(v[9:])
	if !ok {
		return ParsedRelease{}, invalidReleaseError(v, "same-day counter must be 1-999 with no leading zero")
	}
	return ParsedRelease{year: year, month: month, day: day, counter: counter}, nil
}

func invalidReleaseError(v, reason string) *opererr.Error {
	var tb textbuf.Buffer
	tb.Str("invalid release version ").Str(strconv.Quote(v))
	if reason == "" {
		tb.Str(": expected ").Str(releaseFormHint)
	} else {
		tb.Str(": ").Str(reason).Str("; expected ").Str(releaseFormHint)
	}
	return opererr.New(tb.String(), releaseFormWhy, releaseFormFix)
}

func isLeapYear(fullYear int) bool {
	if fullYear%400 == 0 {
		return true
	}
	if fullYear%100 == 0 {
		return false
	}
	return fullYear%4 == 0
}

func daysInMonth(fullYear, month int) int {
	switch month {
	case 1, 3, 5, 7, 8, 10, 12:
		return 31
	case 4, 6, 9, 11:
		return 30
	case 2:
		if isLeapYear(fullYear) {
			return 29
		}
		return 28
	default:
		return 0
	}
}

// CompareReleases compares two Ze releases (YY.MM.DD or YY.MM.DD.N format).
// Returns -1 if a < b, 0 if a == b, 1 if a > b.
// Unparseable releases (e.g. "dev", "dev-26.12.03", "") sort as infinitely old
// (-1 against any valid release).
func CompareReleases(a, b string) int {
	av, aerr := ParseRelease(a)
	bv, berr := ParseRelease(b)

	if aerr != nil {
		if berr != nil {
			return 0
		}
		return -1
	}
	if berr != nil {
		return 1
	}

	return av.Compare(bv)
}

// IsNewerRelease returns true if candidate release is newer than base.
// Returns false when candidate is unparseable (unknown is never "newer").
func IsNewerRelease(candidate, base string) bool {
	return CompareReleases(candidate, base) > 0
}

// IsValidRelease reports whether v is a valid Ze release in YY.MM.DD or
// YY.MM.DD.N form with calendar date bounds and same-day counter 1-999.
func IsValidRelease(v string) bool {
	_, err := ParseRelease(v)
	return err == nil
}

func parseTwoDigits(s string) (int, bool) {
	if len(s) != 2 {
		return 0, false
	}
	if s[0] < '0' {
		return 0, false
	}
	if s[0] > '9' {
		return 0, false
	}
	if s[1] < '0' {
		return 0, false
	}
	if s[1] > '9' {
		return 0, false
	}
	return int(s[0]-'0')*10 + int(s[1]-'0'), true
}

func parseDayCounter(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	if len(s) > 3 {
		return 0, false
	}
	if s[0] < '1' {
		return 0, false
	}
	if s[0] > '9' {
		return 0, false
	}
	counter := 0
	for i := range len(s) {
		b := s[i]
		if b < '0' {
			return 0, false
		}
		if b > '9' {
			return 0, false
		}
		counter = counter*10 + int(b-'0')
	}
	if counter > maxDayCounter {
		return 0, false
	}
	return counter, true
}

// HTTPHeader returns a compact version string for the X-Ze-Version HTTP header.
// Format: "ze/26.04.05 (ac8f5391; go1.26; darwin/arm64)".
func HTTPHeader() string {
	mu.RLock()
	v := release
	mu.RUnlock()
	i := readInfo()
	rev, mod := resolvedCommit(i)

	var tb textbuf.Buffer
	tb.Str("ze/").Str(v).Str(" (")
	if rev != "" {
		tb.Str(rev)
		if mod {
			tb.Byte('+')
		}
		tb.Str("; ")
	}
	tb.Str(i.goVer).Str("; ").Str(runtime.GOOS).Byte('/').Str(runtime.GOARCH).Byte(')')
	return tb.String()
}

// EnvKeyHideVersion is the Ze env key an operator writes as
// `environment { hide-version true; }` in the config file. The config loader
// plumbs the YANG leaf into this key (internal/component/config/apply_env.go,
// envPlumbingTable), and it names this constant rather than repeating the
// spelling, so the import that carries the name also carries the registration
// below.
//
// The registration lives here, beside the only reader, as
// internal/core/privilege registers ze.user beside its own reader. env.Get and
// env.Set both end the process on an unregistered key, so a package that reads
// a key and leaves its registration to another component fails in every build
// that links one and not the other.
const EnvKeyHideVersion = "ze.hide-version"

// Env var registration for the HTTP version banner.
var _ = env.MustRegister(env.EnvEntry{
	Key:         EnvKeyHideVersion,
	Type:        "bool",
	Default:     "false",
	Description: "Hide the X-Ze-Version banner on every HTTP response",
})

// HTTPHeaderHidden reports whether the operator asked Ze to keep the build
// banner off its HTTP responses. Every writer of X-Ze-Version MUST consult it
// before the write, so one setting covers the web interface and the looking
// glass together.
//
// HTTPHeader stays the banner producer and answers the same string either way:
// an empty banner would be a value a caller cannot tell from a build that
// carries no version.
//
// The default is false, so a configuration that says nothing keeps the header
// exactly as it is today and the hardening is opt-in.
//
// The value is read on each response rather than cached. Both callers are
// control-plane HTTP surfaces, where one registry lookup costs less than a
// second copy of the setting that can disagree with the registry.
func HTTPHeaderHidden() bool {
	return env.GetBool(EnvKeyHideVersion, false)
}
