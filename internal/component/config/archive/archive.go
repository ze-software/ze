// Design: docs/guide/config-archive.md -- config archive: locations, triggers, filenames, upload and pruning

package archive

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/system"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redact"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Trigger keywords for archive blocks.
// enumeration: gated by TestTriggerVocabularyMatchesModel
const (
	TriggerCommit = "commit"
	TriggerManual = "manual"
	TriggerDaily  = "daily"
	TriggerHourly = "hourly"
)

// DefaultFilenameFormat is the default archive filename format when none is configured.
const DefaultFilenameFormat = "{name}-{host}-{date}-{time}"

const (
	archiveEntryErrFmt = "archive %s: %w"
	archiveToFileFmt   = "archive to file %s: %w"
)

// ArchiveConfig is the runtime representation of one named archive block.
type ArchiveConfig struct {
	Name          string
	Location      string
	SourceAddress string
	Username      string
	Password      string //nolint:gosec // G117: config field, masked via ze:sensitive, never logged
	Filename      string // Format string with tokens
	Timeout       time.Duration
	Trigger       string
	OnChange      bool
}

// InvalidArchiveEntry records one named archive entry that failed validation
// during extraction, alongside its redacted cause.
type InvalidArchiveEntry struct {
	Name  string
	Cause error
}

// ArchiveEntries holds the per-entry result of extracting system/archive[*]:
// usable destinations in configuration order, and individual refusals keyed by
// entry name.
type ArchiveEntries struct {
	Valid   []ArchiveConfig
	Invalid []InvalidArchiveEntry
}

// Err returns nil when every archive entry is valid, or the joined per-entry
// errors naming each invalid archive block.
func (e ArchiveEntries) Err() error {
	if len(e.Invalid) == 0 {
		return nil
	}
	errs := make([]error, 0, len(e.Invalid))
	for _, inv := range e.Invalid {
		errs = append(errs, fmt.Errorf(archiveEntryErrFmt, inv.Name, inv.Cause))
	}
	return errors.Join(errs...)
}

// Notifier is called after a successful save to archive the config
// to configured locations. Returns a slice of errors: one per location whose
// write failed, and one per location written whose commit-revisions pruning
// failed. Returns nil if all locations succeed or no locations are configured.
type Notifier func(content []byte) []error

// PrepareContent parses raw config bytes in their detected source format
// (hierarchical, set, or set-with-metadata) and serializes them back in the
// same format with every ze:sensitive leaf $9$-encoded, preserving stored $9$
// spellings, comments, and session metadata.
func PrepareContent(raw []byte) ([]byte, error) {
	schema, err := config.YANGSchema()
	if err != nil {
		return nil, fmt.Errorf("prepare archive content: load schema: %w", err)
	}
	tree, meta, format, err := parseArchiveContent(raw, schema)
	if err != nil {
		return nil, fmt.Errorf("prepare archive content: %w", err)
	}
	return serializeArchiveTree(tree, format, meta, schema), nil
}

// PrepareTreeContent serializes an already-parsed config tree (and optional
// MetaTree when format is config.FormatSetMeta) in format with every
// ze:sensitive leaf $9$-encoded, preserving stored $9$ spellings and comments.
func PrepareTreeContent(tree *config.Tree, format config.ConfigFormat, meta *config.MetaTree) ([]byte, error) {
	if tree == nil {
		return nil, errors.New("prepare archive content: config tree is nil")
	}
	schema, err := config.YANGSchema()
	if err != nil {
		return nil, fmt.Errorf("prepare archive content: load schema: %w", err)
	}
	return serializeArchiveTree(tree, format, meta, schema), nil
}

// parseArchiveContent parses raw config bytes in their detected source format
// without pruning inactive nodes so archive backups stay restorable.
func parseArchiveContent(raw []byte, schema *config.Schema) (*config.Tree, *config.MetaTree, config.ConfigFormat, error) {
	text := string(raw)
	format := config.DetectFormat(text)
	switch format {
	case config.FormatHierarchical:
		tree, err := config.NewParser(schema).Parse(text)
		if err != nil {
			return nil, nil, format, err
		}
		return tree, nil, format, nil
	case config.FormatSet:
		tree, err := config.NewSetParser(schema).Parse(text)
		if err != nil {
			return nil, nil, format, err
		}
		return tree, nil, format, nil
	case config.FormatSetMeta:
		tree, meta, err := config.NewSetParser(schema).ParseWithMeta(text)
		if err != nil {
			return nil, nil, format, err
		}
		return tree, meta, format, nil
	default:
		panic("BUG: archive: unknown config format")
	}
}

func serializeArchiveTree(tree *config.Tree, format config.ConfigFormat, meta *config.MetaTree, schema *config.Schema) []byte {
	switch format {
	case config.FormatHierarchical:
		return []byte(config.Serialize(tree, schema))
	case config.FormatSet:
		return []byte(config.SerializeSet(tree, schema))
	case config.FormatSetMeta:
		return []byte(config.SerializeSetWithMeta(tree, meta, schema))
	default:
		panic("BUG: archive: unknown config format")
	}
}

// NewNotifier creates a Notifier for the given named archive configs.
// It prepares the restorable secret-encoded payload once before fan-out so
// plaintext sensitive leaves never reach files, HTTP uploads, or archive
// events. Uses fan-out: all configs are attempted regardless of individual
// failures. eventFn is called after each successful archive (may be nil).
func NewNotifier(configFile string, configs []ArchiveConfig, sys *system.SystemConfig, eventFn EventEmitter) Notifier {
	return func(content []byte) []error {
		prepared, err := PrepareContent(content)
		if err != nil {
			return []error{err}
		}
		return deliverPrepared(prepared, configFile, configs, sys, eventFn)
	}
}

// NewPreparedNotifier creates a Notifier for callers whose payload was already
// serialized with PrepareTreeContent (such as an accepted boot snapshot after
// an archive block exclusion). It delivers the prepared bytes as-is without
// re-parsing.
func NewPreparedNotifier(configFile string, configs []ArchiveConfig, sys *system.SystemConfig, eventFn EventEmitter) Notifier {
	return func(prepared []byte) []error {
		return deliverPrepared(prepared, configFile, configs, sys, eventFn)
	}
}

func deliverPrepared(prepared []byte, configFile string, configs []ArchiveConfig, sys *system.SystemConfig, eventFn EventEmitter) []error {
	var errs []error
	ts := time.Now()

	for i := range configs {
		ac := &configs[i]
		filename := FormatFilename(ac.Filename, configFile, sys, ac.Name, ts)
		if err := archiveToLocation(prepared, ac, filename); err != nil {
			errs = append(errs, fmt.Errorf(archiveEntryErrFmt, ac.Name, err))
			continue
		}
		if eventFn != nil {
			eventFn(ac.Name, filename, prepared)
		}
		if err := pruneAfterWrite(*ac, configFile, sys); err != nil {
			errs = append(errs, fmt.Errorf(archiveEntryErrFmt, ac.Name, err))
		}
	}

	return errs
}

// pruneAfterWrite applies commit-revisions to the location one archive block
// has just written to. A cap of 0 keeps every file. Every archive write path
// calls it: the notifier, the boot archive and each daily or hourly archive.
func pruneAfterWrite(ac ArchiveConfig, configFile string, sys *system.SystemConfig) error {
	if sys.CommitRevisions == 0 {
		return nil
	}
	matcher, err := ArchiveMatcher(ac.Filename, configFile, sys, ac.Name)
	if err != nil {
		return err
	}
	return PruneFileArchives(ac.Location, sys.CommitRevisions, matcher)
}

// FormatFilename generates a filename by substituting tokens in the format string.
// Tokens: {name} = config basename, {host} = system host, {domain} = system domain,
// {date} = YYYYMMDD, {time} = HHMMSS, {archive} = archive block name.
// Always appends .conf extension.
func FormatFilename(format, configFile string, sys *system.SystemConfig, archiveName string, ts time.Time) string {
	if format == "" {
		format = DefaultFilenameFormat
	}

	r := strings.NewReplacer(
		"{name}", configBaseName(configFile),
		"{host}", sys.Host,
		"{domain}", sys.Domain,
		"{date}", ts.Format(dateLayout),
		"{time}", ts.Format(timeLayout),
		"{archive}", archiveName,
	)

	return r.Replace(format) + ".conf"
}

// Layouts of the {date} and {time} filename tokens. ArchiveMatcher derives
// the digit count it accepts from their length.
const (
	dateLayout = "20060102"
	timeLayout = "150405"
)

// configBaseName is the {name} token: the config file name without directory
// or extension.
func configBaseName(configFile string) string {
	base := filepath.Base(configFile)
	return strings.TrimSuffix(base, filepath.Ext(base))
}

// RedactURL sanitizes a URL string by replacing any embedded userinfo
// (password or bare secret) with "<redacted>", failing closed on unparseable URLs.
func RedactURL(rawURL string) string {
	return redact.URL(rawURL)
}

// ToFile writes content atomically to a file in the target directory.
// Creates the destination directory if needed.
func ToFile(content []byte, destDir, filename string) error {
	if err := os.MkdirAll(destDir, 0o750); err != nil {
		return fmt.Errorf("archive create directory %s: %w", destDir, err)
	}

	destPath := filepath.Join(destDir, filename)

	// Path traversal check: reject filenames that escape the destination directory.
	// Config tokens like {host} could contain path separators (e.g., "../../etc/cron.d/evil").
	cleanDir := filepath.Clean(destDir) + string(filepath.Separator)
	if !strings.HasPrefix(filepath.Clean(destPath)+string(filepath.Separator), cleanDir) {
		return fmt.Errorf("archive filename %q escapes destination directory %s", filename, destDir)
	}

	if filepath.Clean(destPath) == filepath.Clean(destDir) {
		return fmt.Errorf("archive to file %s: target is a directory", destPath)
	}

	// Publish atomically on the destination filesystem: stage privately, sync,
	// rename into place, then sync the parent directory.
	tmpFile, err := os.CreateTemp(destDir, ".ze-archive-*")
	if err != nil {
		return fmt.Errorf(archiveToFileFmt, destPath, err)
	}
	tmpPath := tmpFile.Name()
	committed := false
	defer func() {
		if !committed {
			os.Remove(tmpPath) //nolint:errcheck // best-effort cleanup of unpublished staging file
		}
	}()

	if err := tmpFile.Chmod(0o600); err != nil {
		tmpFile.Close() //nolint:errcheck // returning earlier chmod error
		return fmt.Errorf(archiveToFileFmt, destPath, err)
	}
	if _, err := tmpFile.Write(content); err != nil {
		tmpFile.Close() //nolint:errcheck // returning earlier write error
		return fmt.Errorf(archiveToFileFmt, destPath, err)
	}
	if err := tmpFile.Sync(); err != nil {
		tmpFile.Close() //nolint:errcheck // returning earlier sync error
		return fmt.Errorf(archiveToFileFmt, destPath, err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf(archiveToFileFmt, destPath, err)
	}
	if err := os.Rename(tmpPath, destPath); err != nil {
		return fmt.Errorf(archiveToFileFmt, destPath, err)
	}
	committed = true

	if err := syncDir(destDir); err != nil {
		return fmt.Errorf(archiveToFileFmt, destPath, err)
	}
	return nil
}

func syncDir(dir string) error {
	d, err := os.Open(dir) //nolint:gosec // destDir already validated by caller
	if err != nil {
		return err
	}
	syncErr := d.Sync()
	closeErr := d.Close()
	if syncErr != nil {
		return syncErr
	}
	return closeErr
}

// ToHTTP POSTs config content to an HTTP(S) endpoint.
// The filename is passed in the X-Archive-Filename header.
//
// Location and credentials are validated before opening any socket so remote
// plain HTTP, URL userinfo, and invalid Basic credentials are refused
// immediately with credentials redacted. When ac.Username or ac.Password is
// non-empty, HTTP Basic authentication is attached via Request.SetBasicAuth.
//
// The upload follows no redirect (archiveClient): a server that answers with
// one gets the POST and nothing more, and the error names the Location it
// answered with and the command that configures it for ac.Name.
func ToHTTP(content []byte, ac *ArchiveConfig, filename string) error {
	if ac == nil {
		return errors.New("archive HTTP upload: archive config is nil")
	}
	if err := validateArchiveLocation(ac.Name, ac.Location); err != nil {
		return err
	}
	if err := validateArchiveCredentials(ac.Name, ac.Username, ac.Password); err != nil {
		return err
	}
	src, err := parseArchiveSource(ac)
	if err != nil {
		return err
	}
	client, err := archiveHTTPClientForSource(src)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), ac.Timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ac.Location, bytes.NewReader(content))
	if err != nil {
		return fmt.Errorf("archive HTTP request: %w", redact.URLError(err))
	}

	req.Header.Set("Content-Type", "text/plain")
	req.Header.Set("X-Archive-Filename", filename)
	// RFC 7617 Section 2: "constructs the user-pass by concatenating the user-id, a single colon (":") character, and the password,"
	if ac.Username != "" || ac.Password != "" {
		req.SetBasicAuth(ac.Username, ac.Password)
	}

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("archive HTTP upload to %s: %w", RedactURL(ac.Location), redact.URLError(err))
	}
	defer func() {
		io.Copy(io.Discard, resp.Body) //nolint:errcheck // drain for connection reuse
		resp.Body.Close()              //nolint:errcheck // close error non-fatal
	}()

	if redirect, ok := redirectOf(resp); ok {
		return redirect.refusal(ac.Name, ac.Location)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("archive HTTP upload to %s: status %d", RedactURL(ac.Location), resp.StatusCode)
	}

	return nil
}

// archiveClient sends every request to an archive location: the upload, and
// the doctor probe that stands in front of it. It follows no redirect. The
// upload carries the whole config with its reversible $9$ secrets, and Go's
// default client re-sends a POST body on a 307 or 308 to any host and any
// scheme, https to http included, so a compromised or misconfigured endpoint,
// or anyone able to inject a redirect, would receive the config. On a 301, 302
// or 303 it re-sends a GET with no body, whose 2xx would read as a successful
// upload of a config nobody stored. A same-origin redirect is refused too: the
// operator configures the final URL instead, so the config goes only where the
// configuration names. The appliance push refuses every redirect the same way
// (internal/appliance/cmd_push.go, refusePushRedirect).
//
// The timeout is the caller's, through the request context. Safe for
// concurrent use.
var archiveClient = &http.Client{CheckRedirect: refuseArchiveRedirect}

// parseArchiveSource validates ac.SourceAddress against ac.Location for an
// HTTP(S) archive upload. Unstated, listener, invalid, unspecified, and
// family-mismatched values are refused without opening any socket.
func parseArchiveSource(ac *ArchiveConfig) (network.SourceAddress, error) {
	cliPath := "system archive " + ac.Name
	if ac.SourceAddress == "" {
		return network.SourceAddress{}, opererr.New(
			cliPath+": source-address is not set",
			"Ze opens this connection, so the configuration states the address it sends from",
			"set "+cliPath+" source-address auto",
		)
	}
	src, err := network.ParseSourceAddress(ac.SourceAddress)
	if err != nil {
		if errors.Is(err, network.ErrUnspecifiedSource) {
			return network.SourceAddress{}, opererr.New(
				cliPath+": source-address "+ac.SourceAddress+" is not an address Ze can send from",
				"it means any address, and the word for that is auto",
				"set "+cliPath+" source-address auto, or give an address of this router",
			)
		}
		return network.SourceAddress{}, opererr.New(
			cliPath+": source-address "+ac.SourceAddress+" is not a valid source address",
			err.Error(),
			"set "+cliPath+" source-address auto, or give an address of this router",
		)
	}
	if src.IsListener() {
		return network.SourceAddress{}, opererr.New(
			cliPath+": source-address listener is not supported on config archive",
			"config archive binds no listener of its own to reuse as an outbound source address",
			"set "+cliPath+" source-address auto, or give an address of this router",
		)
	}
	target := archiveURLHost(ac.Location)
	if err := network.CheckSourceFamily(src, target); err != nil {
		return network.SourceAddress{}, opererr.New(
			cliPath+": "+err.Error(),
			"source-address and target must use the same IP address family",
			"set "+cliPath+" source-address auto, or give an address of the same family as "+target,
		)
	}
	return src, nil
}

// archiveHTTPClientForSource returns a copy of archiveClient whose transport
// dials outbound TCP connections through network.NewHTTPTransport / RealDialer
// bound to src, preserving refuseArchiveRedirect and any TLS settings
// installed via WithArchiveClientForTest.
func archiveHTTPClientForSource(src network.SourceAddress) (*http.Client, error) {
	base := archiveClient
	if base.Transport == nil {
		tr, err := network.NewHTTPTransport(network.WithDialSource(src))
		if err != nil {
			return nil, err
		}
		cp := *base
		cp.Transport = tr
		cp.CheckRedirect = refuseArchiveRedirect
		return &cp, nil
	}
	var dialer network.RealDialer
	if err := dialer.SetSourceAddress(src); err != nil {
		return nil, err
	}
	t, ok := base.Transport.(*http.Transport)
	if !ok {
		cp := *base
		cp.CheckRedirect = refuseArchiveRedirect
		return &cp, nil
	}
	cloned := t.Clone()
	cloned.DialContext = dialer.DialContext
	cloned.Dial = nil //nolint:staticcheck // clear deprecated Dial hook so DialContext always runs
	cp := *base
	cp.Transport = cloned
	cp.CheckRedirect = refuseArchiveRedirect
	return &cp, nil
}

// refuseArchiveRedirect answers http.ErrUseLastResponse, so the client hands
// back the 3xx answer unfollowed and redirectOf reads its Location.
func refuseArchiveRedirect(_ *http.Request, _ []*http.Request) error {
	return http.ErrUseLastResponse
}

// uploadRedirect is a 3xx answer from an archive location that names another
// location.
type uploadRedirect struct {
	status int
	target string // the Location the server answered with, resolved against the request and redacted
}

// redirectOf answers the redirect resp carries. A 3xx with no Location, or
// with one that does not parse, names nowhere to configure, so it is not a
// redirect and the caller's status check reports it.
func redirectOf(resp *http.Response) (uploadRedirect, bool) {
	if resp.StatusCode < 300 {
		return uploadRedirect{}, false
	}
	if resp.StatusCode > 399 {
		return uploadRedirect{}, false
	}
	target, err := resp.Location()
	if err != nil {
		return uploadRedirect{}, false
	}
	return uploadRedirect{status: resp.StatusCode, target: RedactURL(target.String())}, true
}

// refusal is the operator error for an upload to location that the server
// answered with r.
func (r uploadRedirect) refusal(archiveName, location string) error {
	return opererr.New(
		"the archive server at "+RedactURL(location)+" answered HTTP "+strconv.Itoa(r.status)+
			", a redirect to "+r.target+", and Ze did not follow it",
		"the upload carries the whole config with its reversible $9$ secrets, so Ze sends it only to the location you configured, never to one a server names",
		"set system archive "+archiveName+" location "+r.target)
}

// archiveToLocation validates ac.Location and dispatches to the appropriate
// uploader based on URL scheme.
func archiveToLocation(content []byte, ac *ArchiveConfig, filename string) error {
	if ac == nil {
		return errors.New("archive upload: archive config is nil")
	}
	if err := validateArchiveLocation(ac.Name, ac.Location); err != nil {
		return err
	}

	parsed, err := url.Parse(ac.Location)
	if err != nil {
		return fmt.Errorf("invalid archive location %q: %w", RedactURL(ac.Location), redact.URLError(err))
	}

	switch parsed.Scheme {
	case config.ArchiveSchemeFile:
		return ToFile(content, parsed.Path, filename)
	case config.ArchiveSchemeHTTP, config.ArchiveSchemeHTTPS:
		return ToHTTP(content, ac, filename)
	}

	return fmt.Errorf("unsupported archive scheme %q in location %q", parsed.Scheme, RedactURL(ac.Location))
}

func archiveLeafPath(name, leaf string) string {
	if name == "" {
		return ""
	}
	var tb textbuf.Buffer
	return tb.Str("system/archive[").Str(name).Str("]/").Str(leaf).String()
}

func validateArchiveLocation(name, location string) error {
	if name == "" {
		return config.ValidateArchiveLocation(location)
	}
	return config.ArchiveLocationValidator().ValidateFn(archiveLeafPath(name, "location"), location)
}

func validateArchiveCredentials(name, username, password string) error {
	var errs []error
	if username != "" {
		// RFC 7617 Section 2
		if err := config.ArchiveUsernameValidator().ValidateFn(archiveLeafPath(name, "username"), username); err != nil {
			errs = append(errs, err)
		}
	}
	if password != "" {
		// RFC 7617 Section 2
		if err := config.ArchivePasswordValidator().ValidateFn(archiveLeafPath(name, "password"), password); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// FilterByTrigger returns only the configs with the given trigger type.
func FilterByTrigger(configs []ArchiveConfig, trigger string) []ArchiveConfig {
	var result []ArchiveConfig

	for _, ac := range configs {
		if ac.Trigger == trigger {
			result = append(result, ac)
		}
	}

	return result
}

// ExtractArchiveEntries extracts named archive blocks from a parsed config tree
// in configuration order, returning valid destinations alongside individual
// named validation failures so one broken entry never hides healthy siblings.
func ExtractArchiveEntries(tree *config.Tree) ArchiveEntries {
	if tree == nil {
		return ArchiveEntries{}
	}
	sys := tree.GetContainer("system")
	if sys == nil {
		return ArchiveEntries{}
	}

	listEntries := sys.GetListOrdered("archive")
	if len(listEntries) == 0 {
		return ArchiveEntries{}
	}

	var result ArchiveEntries

	for _, entry := range listEntries {
		ac := ArchiveConfig{
			Name:     entry.Key,
			Filename: DefaultFilenameFormat,
			Timeout:  30 * time.Second,
			Trigger:  TriggerManual,
		}

		if loc, ok := entry.Value.Get("location"); ok {
			ac.Location = loc
		}
		if src, ok := entry.Value.Get("source-address"); ok {
			ac.SourceAddress = src
		}
		if user, ok := entry.Value.Get("username"); ok {
			ac.Username = user
		}
		if pass, ok := entry.Value.Get("password"); ok {
			ac.Password = pass
		}
		if fn, ok := entry.Value.Get("filename"); ok && fn != "" {
			ac.Filename = fn
		}
		if tr, ok := entry.Value.Get("trigger"); ok && tr != "" {
			ac.Trigger = tr
		}
		if oc, ok := entry.Value.Get("on-change"); ok {
			ac.OnChange = oc == "true"
		}

		var entryErrs []error
		if to, ok := entry.Value.Get("timeout"); ok {
			d, err := config.ParseArchiveTimeout(to)
			if err != nil {
				entryErrs = append(entryErrs, err)
			} else {
				ac.Timeout = d
			}
		}
		if ac.Location != "" {
			if err := validateArchiveLocation(ac.Name, ac.Location); err != nil {
				entryErrs = append(entryErrs, err)
			}
		}
		if err := validateArchiveCredentials(ac.Name, ac.Username, ac.Password); err != nil {
			entryErrs = append(entryErrs, err)
		}

		if len(entryErrs) > 0 {
			result.Invalid = append(result.Invalid, InvalidArchiveEntry{
				Name:  entry.Key,
				Cause: errors.Join(entryErrs...),
			})
			continue
		}
		result.Valid = append(result.Valid, ac)
	}

	return result
}

// ExtractConfigs extracts named archive blocks from a parsed config tree.
// Reads from system.archive list entries.
// Returns nil and no error if no system block or no archive entries exist.
//
// Each entry's timeout, non-empty location, and credentials are validated;
// valid entries are returned in configuration order alongside the joined error
// for any invalid entries. Callers that handle per-entry failures directly
// SHOULD call ExtractArchiveEntries instead.
func ExtractConfigs(tree *config.Tree) ([]ArchiveConfig, error) {
	entries := ExtractArchiveEntries(tree)
	return entries.Valid, entries.Err()
}

// ArchiveMatcher returns the pattern that a file name matches when this
// archive block could have written it: the whole format, with {date} as 8
// digits, {time} as 6 digits, every other token as its literal value, and the
// .conf extension. Pruning counts and removes only matching files, so a file
// that differs from the format anywhere but in those digits is never touched,
// even when the format starts with {date} or {time}. A file someone else gave
// a name of the same shape is counted as one of this block's copies.
//
// The literal parts are quoted first and the tokens replaced in the quoted
// text: QuoteMeta escapes each brace, so a token reads `\{name\}` there.
//
// The error is an operating error, not a Ze defect: Go's regexp refuses a
// pattern that is not valid UTF-8, and the config file name, the host, the
// domain, the block name and the format all come from outside Ze.
func ArchiveMatcher(format, configFile string, sys *system.SystemConfig, archiveName string) (*regexp.Regexp, error) {
	if format == "" {
		format = DefaultFilenameFormat
	}

	r := strings.NewReplacer(
		regexp.QuoteMeta("{name}"), regexp.QuoteMeta(configBaseName(configFile)),
		regexp.QuoteMeta("{host}"), regexp.QuoteMeta(sys.Host),
		regexp.QuoteMeta("{domain}"), regexp.QuoteMeta(sys.Domain),
		regexp.QuoteMeta("{date}"), "[0-9]{"+strconv.Itoa(len(dateLayout))+"}",
		regexp.QuoteMeta("{time}"), "[0-9]{"+strconv.Itoa(len(timeLayout))+"}",
		regexp.QuoteMeta("{archive}"), regexp.QuoteMeta(archiveName),
	)

	matcher, err := regexp.Compile("^" + r.Replace(regexp.QuoteMeta(format)) + `\.conf$`)
	if err != nil {
		return nil, fmt.Errorf("archive filename matcher: %w", err)
	}
	return matcher, nil
}

// PruneFileArchives removes the oldest files that matcher accepts from a
// file:// archive location, keeping at most maxKeep of them; build matcher
// with ArchiveMatcher. Files are ordered by modification time, and files with
// equal times by name, so the choice is the same on every run. A file that
// is gone by the time it is examined is skipped. Non-file schemes are
// ignored: the receiving server decides what to keep. The error reports a
// directory that cannot be read and every file that could not be removed.
func PruneFileArchives(location string, maxKeep uint16, matcher *regexp.Regexp) error {
	parsed, err := url.Parse(location)
	if err != nil {
		return errors.New("prune: archive location does not parse")
	}
	if parsed.Scheme != config.ArchiveSchemeFile {
		return nil
	}

	dir := parsed.Path
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("prune %s: %w", dir, err)
	}

	type fileWithTime struct {
		name    string
		modTime time.Time
	}
	var files []fileWithTime
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if !matcher.MatchString(e.Name()) {
			continue
		}
		info, err := e.Info()
		if errors.Is(err, fs.ErrNotExist) {
			continue // removed since the listing: nothing left to prune
		}
		if err != nil {
			return fmt.Errorf("prune: %w", err)
		}
		files = append(files, fileWithTime{name: e.Name(), modTime: info.ModTime()})
	}

	if len(files) <= int(maxKeep) {
		return nil
	}

	sort.Slice(files, func(i, j int) bool {
		if files[i].modTime.Equal(files[j].modTime) {
			return files[i].name < files[j].name
		}
		return files[i].modTime.Before(files[j].modTime)
	})

	var errs []error
	for _, f := range files[:len(files)-int(maxKeep)] {
		if err := os.Remove(filepath.Join(dir, f.name)); err != nil {
			errs = append(errs, fmt.Errorf("prune: %w", err))
		}
	}
	return errors.Join(errs...)
}

// ChangeTracker tracks config content changes per archive name using SHA-256 hashes.
// Thread-safe. Resets on daemon restart (in-memory only).
type ChangeTracker struct {
	mu     sync.Mutex
	hashes map[string][32]byte
}

// NewChangeTracker creates a new empty change tracker.
func NewChangeTracker() *ChangeTracker {
	return &ChangeTracker{
		hashes: make(map[string][32]byte),
	}
}

// IsChanged reports whether content differs from the last recorded digest for
// name, without mutating tracked state. First check for a name returns true.
func (ct *ChangeTracker) IsChanged(name string, content []byte) bool {
	ct.mu.Lock()
	defer ct.mu.Unlock()

	oldHash, exists := ct.hashes[name]
	// refuse-by-default: guards Scheduler.fireByTrigger -- no prior delivery recorded yet, so the archive must run
	if !exists {
		return true
	}

	return oldHash != sha256.Sum256(content)
}

// Record stores the SHA-256 digest of content as the last successfully
// delivered baseline for name.
func (ct *ChangeTracker) Record(name string, content []byte) {
	ct.mu.Lock()
	defer ct.mu.Unlock()

	ct.hashes[name] = sha256.Sum256(content)
}

// HasChanged returns true if the content has changed since the last check for this name.
// First call for a name always returns true (boot behavior — no baseline yet).
func (ct *ChangeTracker) HasChanged(name string, content []byte) bool {
	ct.mu.Lock()
	defer ct.mu.Unlock()

	newHash := sha256.Sum256(content)

	oldHash, exists := ct.hashes[name]
	ct.hashes[name] = newHash

	// refuse-by-default: guards NewChangeTracker -- no prior baseline recorded yet, so the first check reports changed
	if !exists {
		return true
	}

	return oldHash != newHash
}
