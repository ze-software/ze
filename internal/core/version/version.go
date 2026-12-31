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
	"maps"
	"os"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	unknownValue    = "unknown"
	commitLenMax    = 12
	baseYear        = 2000
	releaseNameLen  = 8
	releaseIndexMax = 9

	releaseFormHint = "YY.WW.DR"
	releaseFormWhy  = "A Ze release is named by the two-digit ISO 8601 week-numbering year (00-99), the two-digit ISO week (01-52, or 01-53 in a 53-week year), the ISO weekday (1 Monday to 7 Sunday) and the release within that day (0-9, 0 first): always 8 characters and 2 dots"
	releaseFormFix  = "use a release name in YY.WW.DR form, for example 26.50.30 for the first release of Wednesday of ISO week 50 of 2026"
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

// Answer is the text the roots print (`ze version [--extended]`): Extended
// when extended, else Short. `show version` answers the same facts as data,
// the release line Short draws and, under `| extensive`, the fields
// BuildIdentity holds, and its text drawing is DrawExtended, the formatter
// Extended uses, so the roots and the command read alike.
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

// Extended returns multi-line version details including VCS and build
// metadata: the running binary's release line and BuildIdentity, drawn by
// DrawExtended.
func Extended() string {
	return DrawExtended(Short(), BuildIdentity())
}

// DrawExtended draws the build details as lines: the release line (as Short
// writes it) first, then one indented line per detail id holds, with no
// trailing newline. It formats only what it is given, so `show version |
// extensive` draws the payload it received, from whichever process answered,
// the way Extended draws the running binary's.
func DrawExtended(releaseLine string, id Identity) string {
	var b textbuf.Buffer
	b.Str(releaseLine).Byte('\n')
	if id.Commit != "" {
		b.Str("  commit:   ").Str(id.Commit)
		if id.Modified {
			b.Str(" (modified)")
		}
		b.Byte('\n')
	}
	if id.VCSTime != "" {
		b.Str("  vcs-time: ").Str(id.VCSTime).Byte('\n')
	}
	b.Str("  go:       ").Str(id.Go).Byte('\n')
	b.Str("  os/arch:  ").Str(id.OS).Byte('/').Str(id.Arch)
	if id.CGO != "" {
		b.Byte('\n').Str("  cgo:      ").Str(id.CGO)
	}
	for _, name := range slices.Sorted(maps.Keys(id.Programs)) {
		b.Byte('\n').Str("  ").PadRight(name+":", programLabelWidth).Byte(' ').Str(id.Programs[name])
	}
	if img := id.Image; img != nil {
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

// Identity holds the build and appliance details that `show system diagnostics`
// and `show version | extensive` report. DrawExtended renders them as text.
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
	// Programs says, by name, which separate programs ze carries, as each
	// owner registered with RegisterProgram answers it.
	Programs map[string]string `json:"programs,omitempty"`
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
	id.Programs = describePrograms()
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

// ParsedRelease is a validated Ze release named YY.WW.DR: the ISO 8601
// week-numbering year minus 2000, the ISO week, the ISO weekday (1 Monday
// through 7 Sunday) and the release's index within that day (0 is the first).
// Its zero value is invalid; construct only through ParseRelease or DayRelease.
type ParsedRelease struct {
	year    int
	week    int
	weekday int
	index   int
}

// Year returns the two-digit ISO 8601 week-numbering year (0..99, representing
// 2000..2099). It is the year the ISO week belongs to, never the calendar year.
func (r ParsedRelease) Year() int { return r.year }

// Week returns the ISO 8601 week (1 through the last ISO week of the year, 52 or 53).
func (r ParsedRelease) Week() int { return r.week }

// Weekday returns the ISO 8601 weekday of the release, 1 (Monday) through 7 (Sunday).
func (r ParsedRelease) Weekday() int { return r.weekday }

// Index returns the release's position within its day, 0 (the first) through 9.
func (r ParsedRelease) Index() int { return r.index }

// Compare orders r against other by year, week, weekday, then index. Every
// field has a fixed width in String, so this order equals the byte order of
// the names, and both equal the order in time.
func (r ParsedRelease) Compare(other ParsedRelease) int {
	return cmp.Or(
		cmp.Compare(r.year, other.year),
		cmp.Compare(r.week, other.week),
		cmp.Compare(r.weekday, other.weekday),
		cmp.Compare(r.index, other.index),
	)
}

// CompareDay orders the day of r against the day of other (year, week,
// weekday), ignoring both indexes.
func (r ParsedRelease) CompareDay(other ParsedRelease) int {
	return cmp.Or(
		cmp.Compare(r.year, other.year),
		cmp.Compare(r.week, other.week),
		cmp.Compare(r.weekday, other.weekday),
	)
}

// String formats r as YY.WW.DR, always eight characters.
func (r ParsedRelease) String() string {
	var tb textbuf.Buffer
	writeTwoDigits(&tb, r.year)
	tb.Byte('.')
	writeTwoDigits(&tb, r.week)
	tb.Byte('.')
	tb.Byte(byte('0' + r.weekday)).Byte(byte('0' + r.index))
	return tb.String()
}

func writeTwoDigits(tb *textbuf.Buffer, n int) {
	if n < 10 {
		tb.Byte('0')
	}
	tb.Int(int64(n))
}

// ParseRelease parses a strict Ze release name in YY.WW.DR form: exactly eight
// characters, dots at index 2 and 5, ASCII digits elsewhere. YY is the ISO
// 8601 week-numbering year minus 2000 (00-99), WW the ISO week (01 through the
// last ISO week of that year, 52 or 53), D the ISO weekday (1 Monday through 7
// Sunday) and R the release within that day (0-9, 0 first). Invalid inputs
// return an operator error naming the expected form.
func ParseRelease(v string) (ParsedRelease, error) {
	if len(v) != releaseNameLen {
		return ParsedRelease{}, invalidReleaseError(v, "a release name is exactly 8 characters")
	}
	if v[2] != '.' {
		return ParsedRelease{}, invalidReleaseError(v, "a dot must separate the year from the week")
	}
	if v[5] != '.' {
		return ParsedRelease{}, invalidReleaseError(v, "a dot must separate the week from the day and release")
	}
	year, ok := parseTwoDigits(v[0:2])
	if !ok {
		return ParsedRelease{}, invalidReleaseError(v, "year must be two ASCII digits 00-99")
	}
	week, ok := parseTwoDigits(v[3:5])
	if !ok {
		return ParsedRelease{}, invalidReleaseError(v, "week must be two ASCII digits")
	}
	weekMax := isoWeeksIn(baseYear + year)
	if week < 1 {
		return ParsedRelease{}, invalidReleaseError(v, "week must be 01-"+strconv.Itoa(weekMax)+" for that ISO year")
	}
	if week > weekMax {
		return ParsedRelease{}, invalidReleaseError(v, "week must be 01-"+strconv.Itoa(weekMax)+" for that ISO year")
	}
	if v[6] < '1' {
		return ParsedRelease{}, invalidReleaseError(v, "the day digit must be the ISO weekday 1 (Monday) to 7 (Sunday)")
	}
	if v[6] > '7' {
		return ParsedRelease{}, invalidReleaseError(v, "the day digit must be the ISO weekday 1 (Monday) to 7 (Sunday)")
	}
	if v[7] < '0' {
		return ParsedRelease{}, invalidReleaseError(v, "the release digit must be 0-9")
	}
	if v[7] > '9' {
		return ParsedRelease{}, invalidReleaseError(v, "the release digit must be 0-9")
	}
	return ParsedRelease{year: year, week: week, weekday: int(v[6] - '0'), index: int(v[7] - '0')}, nil
}

// DayRelease returns the release with index in the day that holds t in UTC:
// DayRelease(2026-12-09, 0) is 26.50.30, the first release of Wednesday of ISO
// week 50, and DayRelease(2027-01-01, 0) is 26.53.50, because that Friday
// belongs to week 53 of ISO year 2026. It refuses an index outside 0-9 and a
// date whose ISO week-year lies outside 2000-2099, which no name can carry.
func DayRelease(t time.Time, index int) (ParsedRelease, error) {
	utc := t.UTC()
	isoYear, week := utc.ISOWeek()
	if isoYear < baseYear {
		return ParsedRelease{}, releaseDayRangeError(utc, isoYear)
	}
	if isoYear > baseYear+99 {
		return ParsedRelease{}, releaseDayRangeError(utc, isoYear)
	}
	if index < 0 {
		return ParsedRelease{}, releaseIndexError(index)
	}
	if index > releaseIndexMax {
		return ParsedRelease{}, releaseIndexError(index)
	}
	weekday := int(utc.Weekday())
	if weekday == 0 {
		// time.Sunday is 0; ISO 8601 numbers Sunday 7.
		weekday = 7
	}
	return ParsedRelease{year: isoYear - baseYear, week: week, weekday: weekday, index: index}, nil
}

func releaseDayRangeError(utc time.Time, isoYear int) *opererr.Error {
	var tb textbuf.Buffer
	tb.Str("cannot name a release for ").Str(utc.Format(time.DateOnly)).
		Str(": its ISO week-year ").Int(int64(isoYear)).Str(" lies outside 2000-2099")
	return opererr.New(tb.String(), releaseFormWhy, "set the system clock to the current UTC time, then check it with: date -u")
}

func releaseIndexError(index int) *opererr.Error {
	var tb textbuf.Buffer
	tb.Str("release index ").Int(int64(index)).Str(" is outside 0-9")
	return opererr.New(tb.String(), releaseFormWhy, releaseFormFix)
}

// isoWeeksIn returns the number of ISO 8601 weeks of ISO year isoYear (52 or
// 53): 28 December always lies in the last ISO week of its year.
func isoWeeksIn(isoYear int) int {
	_, week := time.Date(isoYear, time.December, 28, 0, 0, 0, 0, time.UTC).ISOWeek()
	return week
}

func invalidReleaseError(v, reason string) *opererr.Error {
	var tb textbuf.Buffer
	tb.Str("invalid release version ").Str(strconv.Quote(v)).
		Str(": ").Str(reason).Str("; expected ").Str(releaseFormHint)
	return opererr.New(tb.String(), releaseFormWhy, releaseFormFix)
}

// CompareReleases compares two Ze releases in YY.WW.DR form.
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

// IsValidRelease reports whether v is a valid Ze release name in YY.WW.DR
// form, with the week bounded by its ISO year, the day 1-7 and the release 0-9.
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
