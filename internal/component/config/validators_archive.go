// Design: docs/guide/config-archive.md — archive location, credential, and timeout forms
// Related: validators_register.go — registers archive-location, archive-username, archive-password, and archive-timeout
// Related: archive/archive.go — the uploader that dispatches on these schemes and uses the credentials and timeout
// RFC: standards/rfc/short/rfc7617.md -- HTTP Basic authentication credential character and transport rules (sec 2, 4)

package config

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redact"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Archive URL schemes. They are declared here, not in the archive package,
// because config validates them at commit and the archive package imports
// config: the uploader's dispatch reads these same constants.
const (
	ArchiveSchemeFile  = "file"
	ArchiveSchemeHTTP  = "http"
	ArchiveSchemeHTTPS = "https"
)

// archiveLocationForms is the accepted-forms clause every location refusal ends with.
const archiveLocationForms = "write a file://, https:// or loopback http:// (127.0.0.1, ::1, localhost) URL, such as file:///var/backups/ze or https://archive.example.com/configs"

const (
	archiveEntryPlaceholder       = "<name>"
	archiveLocationPrefix         = "archive location "
	archiveLeafLocation           = "location"
	archiveLeafUsername           = "username"
	archiveLeafPassword           = "password"
	archiveFixJoin                = " and "
	archiveURLPasswordPlaceholder = "<the password from the URL>"
	archivePasswordInURLWhy       = "a password in the URL is stored, shown by ze config show and copied into every archive in clear, while the password leaf keeps it encoded and masked"
	archiveClearLocationWhy       = "the location is stored, shown by ze config show and copied into every archive in clear, so Ze takes Basic auth credentials only from the username and password leaves"
)

var errEmptyArchiveLocation = errors.New("archive location is empty; " + archiveLocationForms)

// ValidateArchiveLocation answers whether the archive uploader can write to
// this URL. It is the one check behind both the commit-time `archive-location`
// validator and the manual `ze config archive` command, so a location that
// commits is a location the uploader dispatches.
func ValidateArchiveLocation(rawURL string) error {
	return validateArchiveLocationForEntry(archiveEntryPlaceholder, rawURL)
}

func validateArchiveLocationForEntry(entryName, rawURL string) error {
	if rawURL == "" {
		return errEmptyArchiveLocation
	}

	parsed, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("archive location %q is not a URL (%w); %s", redact.URL(rawURL), redact.URLError(err), archiveLocationForms)
	}

	switch parsed.Scheme {
	case ArchiveSchemeFile, ArchiveSchemeHTTP, ArchiveSchemeHTTPS:
		// Supported archive schemes are validated below.
	case "":
		return fmt.Errorf("archive location %q has no URL scheme, so Ze cannot tell where to write; %s",
			redact.URL(rawURL), archiveLocationForms)
	default:
		return fmt.Errorf("archive location %q uses scheme %q, which Ze cannot upload to; %s",
			redact.URL(rawURL), parsed.Scheme, archiveLocationForms)
	}

	if parsed.User != nil {
		return refuseArchiveLocationUserinfo(entryName, rawURL, parsed)
	}

	switch parsed.Scheme {
	case ArchiveSchemeFile:
		return nil
	case ArchiveSchemeHTTPS:
		if parsed.Hostname() == "" {
			return refuseArchiveLocationMissingHost(entryName, rawURL, parsed,
				"an https:// archive location must name the server to upload to")
		}
		return nil
	case ArchiveSchemeHTTP:
		return validateArchiveHTTPLocation(entryName, rawURL, parsed)
	default:
		panic("BUG: unreachable archive scheme: " + parsed.Scheme)
	}
}

func validateArchiveHTTPLocation(entryName, rawURL string, parsed *url.URL) error {
	host := parsed.Hostname()
	if host == "" {
		return refuseArchiveLocationMissingHost(entryName, rawURL, parsed,
			"an archive upload must name a server over https://, or a loopback host (127.0.0.1, ::1 or localhost) over plain http://")
	}
	// RFC 7617 Section 4: "Because Basic authentication involves the cleartext transmission of passwords, it SHOULD NOT be used (without enhancements such as HTTPS [RFC2818]) to protect sensitive or valuable information."
	if slices.Contains(loopbackFetchHosts, host) {
		return nil
	}
	upgraded := *parsed
	upgraded.Scheme = ArchiveSchemeHTTPS

	var problem, fix textbuf.Buffer
	problem.Str(archiveLocationPrefix).Str(strconv.Quote(redact.URL(rawURL))).
		Str(" uploads to ").Str(host).Str(" over plain http")
	appendArchiveSet(&fix, entryName, archiveLeafLocation, upgraded.String())
	return opererr.New(
		problem.String(),
		"the upload carries the whole config with its reversible $9$ secrets and any Basic auth credentials in clear (RFC 7617 Section 4), so Ze sends plain http only to 127.0.0.1, ::1 or localhost",
		fix.String(),
	)
}

func refuseArchiveLocationMissingHost(entryName, rawURL string, parsed *url.URL, why string) error {
	var problem, fix textbuf.Buffer
	problem.Str(archiveLocationPrefix).Str(strconv.Quote(redact.URL(rawURL))).Str(" has no host")
	appendArchiveSet(&fix, entryName, archiveLeafLocation, archivePlaceholderHTTPSLocation(parsed))
	return opererr.New(problem.String(), why, fix.String())
}

func refuseArchiveLocationUserinfo(entryName, rawURL string, parsed *url.URL) error {
	cleanLoc, remoteHTTP := archiveCleanedLocation(parsed)
	redacted := redact.URL(rawURL)
	user := parsed.User.Username()
	pass, hasPass := parsed.User.Password()

	var problem, why, fix textbuf.Buffer
	problem.Str(archiveLocationPrefix).Str(strconv.Quote(redacted))

	switch {
	case hasPass && user != "" && pass != "":
		problem.Str(" carries a username and a password in the URL")
		why.Str(archivePasswordInURLWhy)
		appendArchiveSet(&fix, entryName, archiveLeafLocation, cleanLoc)
		fix.Str(archiveFixJoin)
		appendArchiveSet(&fix, entryName, archiveLeafUsername, user)
		fix.Str(archiveFixJoin)
		appendArchiveSet(&fix, entryName, archiveLeafPassword, archiveURLPasswordPlaceholder)
	case hasPass && user == "" && pass != "":
		problem.Str(" carries a password in the URL")
		why.Str(archivePasswordInURLWhy)
		appendArchiveSet(&fix, entryName, archiveLeafLocation, cleanLoc)
		fix.Str(archiveFixJoin)
		appendArchiveSet(&fix, entryName, archiveLeafPassword, archiveURLPasswordPlaceholder)
	case hasPass && user != "" && pass == "":
		problem.Str(" carries a username and an empty password in the URL")
		why.Str(archiveClearLocationWhy)
		appendArchiveSet(&fix, entryName, archiveLeafLocation, cleanLoc)
		fix.Str(archiveFixJoin)
		appendArchiveSet(&fix, entryName, archiveLeafUsername, user)
	case !hasPass && user != "":
		problem.Str(" carries a username or a secret in the URL")
		why.Str("a secret belongs in the password leaf, which keeps it encoded and masked, while the username leaf is stored and shown in clear")
		appendArchiveSet(&fix, entryName, archiveLeafLocation, cleanLoc)
		fix.Str(archiveFixJoin)
		appendArchiveSet(&fix, entryName, archiveLeafPassword, "<the secret from the URL>")
		fix.Str(", or for a plain username ")
		appendArchiveSet(&fix, entryName, archiveLeafUsername, "<the username from the URL>")
	default:
		problem.Str(" carries empty userinfo in the URL")
		why.Str(archiveClearLocationWhy)
		appendArchiveSet(&fix, entryName, archiveLeafLocation, cleanLoc)
	}

	if remoteHTTP {
		why.Str("; remote uploads also require https:// (plain http:// is accepted only for 127.0.0.1, ::1 or localhost)")
	}
	return opererr.New(problem.String(), why.String(), fix.String())
}

func archiveCleanedLocation(parsed *url.URL) (string, bool) {
	if parsed.Scheme == ArchiveSchemeFile {
		cleaned := *parsed
		cleaned.User = nil
		return cleaned.String(), false
	}
	host := parsed.Hostname()
	if host == "" {
		return archivePlaceholderHTTPSLocation(parsed), false
	}
	cleaned := *parsed
	cleaned.User = nil
	if parsed.Scheme == ArchiveSchemeHTTP {
		if !slices.Contains(loopbackFetchHosts, host) {
			cleaned.Scheme = ArchiveSchemeHTTPS
			return cleaned.String(), true
		}
	}
	return cleaned.String(), false
}

func archivePlaceholderHTTPSLocation(parsed *url.URL) string {
	path := parsed.EscapedPath()
	if path == "" {
		path = "/<path>"
	}
	var tb textbuf.Buffer
	tb.Str("https://<archive server>")
	if !strings.HasPrefix(path, "/") {
		tb.Byte('/')
	}
	tb.Str(path)
	if parsed.RawQuery != "" {
		tb.Byte('?').Str(parsed.RawQuery)
	}
	return tb.String()
}

func archiveEntryName(path string) string {
	_, rest, ok := strings.Cut(path, "archive[")
	if !ok {
		return archiveEntryPlaceholder
	}
	name, _, ok := strings.Cut(rest, "]")
	if !ok {
		return archiveEntryPlaceholder
	}
	if name == "" {
		return archiveEntryPlaceholder
	}
	return name
}

func appendArchiveSet(tb *textbuf.Buffer, entryName, leaf, value string) {
	tb.Str("set system archive ").Str(entryName).Byte(' ').Str(leaf).Byte(' ').Str(value)
}

// ParseArchiveTimeout converts an archive `timeout` leaf to a duration. A
// value that is not a Go duration, or is not above zero, is an error: an
// invalid timeout never becomes the 30s default, which is for an absent leaf.
func ParseArchiveTimeout(value string) (time.Duration, error) {
	d, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("archive timeout %q is not a Go duration; write a number and a unit, such as 30s or 2m", value)
	}
	if d <= 0 {
		return 0, fmt.Errorf("archive timeout %q is not above zero, so every upload would give up at once; write a positive duration, such as 30s or 2m", value)
	}
	return d, nil
}

// ArchiveLocationValidator refuses an archive location the uploader cannot
// dispatch. Without it the manual command was the only check, and a
// `trigger commit` entry with an ftp:// location committed and then failed
// every later commit's archive at runtime.
func ArchiveLocationValidator() yang.CustomValidator {
	return yang.CustomValidator{
		ValidateFn: func(path string, value any) error {
			str, ok := value.(string)
			if !ok {
				return fmt.Errorf("archive location must be a string, got %T", value)
			}
			return validateArchiveLocationForEntry(archiveEntryName(path), str)
		},
	}
}

// ArchiveTimeoutValidator refuses an archive timeout that is not a positive
// Go duration, which the uploader used to replace with 30s in silence.
func ArchiveTimeoutValidator() yang.CustomValidator {
	return yang.CustomValidator{
		ValidateFn: func(_ string, value any) error {
			str, ok := value.(string)
			if !ok {
				return fmt.Errorf("archive timeout must be a string, got %T", value)
			}
			_, err := ParseArchiveTimeout(str)
			return err
		},
	}
}

// ArchiveUsernameValidator refuses an archive HTTP Basic username that holds a
// colon or a control character (RFC 7617 Section 2).
func ArchiveUsernameValidator() yang.CustomValidator {
	return yang.CustomValidator{
		ValidateFn: func(path string, value any) error {
			str, ok := value.(string)
			if !ok {
				return fmt.Errorf("archive username must be a string, got %T", value)
			}
			return validateArchiveUsername(archiveEntryName(path), str)
		},
	}
}

func validateArchiveUsername(entryName, username string) error {
	// RFC 7617 Section 2: "Furthermore, a user-id containing a colon character is invalid, as the first colon in a user-pass string separates user-id and password from one another; text after the first colon is part of the password."
	if before, _, hasColon := strings.Cut(username, ":"); hasColon {
		var problem, why, fix textbuf.Buffer
		problem.Str("archive username ").Str(strconv.Quote(username)).Str(" holds a colon")
		why.Str("HTTP Basic authentication joins the username and password at the first colon, so the server would read the user as ").
			Str(strconv.Quote(before)).
			Str(" and the rest as part of the password (RFC 7617 Section 2)")
		appendArchiveSet(&fix, entryName, archiveLeafUsername, "<a username without a colon>")
		return opererr.New(problem.String(), why.String(), fix.String())
	}

	// RFC 7617 Section 2: "The user-id and password MUST NOT contain any control characters (see "CTL" in Appendix B.1 of [RFC5234])."
	if ctrl, found := firstControlRune(username); found {
		var problem, fix textbuf.Buffer
		problem.Str("archive username ").Str(strconv.Quote(username)).
			Str(" holds the control character ").Str(formatControlCodePoint(ctrl))
		appendArchiveSet(&fix, entryName, archiveLeafUsername, "<the username without control characters>")
		return opererr.New(
			problem.String(),
			"HTTP Basic authentication forbids control characters in the username and the password (RFC 7617 Section 2), so Ze cannot send this username to any server",
			fix.String(),
		)
	}
	return nil
}

// ArchivePasswordValidator refuses an archive HTTP Basic password that holds a
// control character (RFC 7617 Section 2). Every refusal withholds the password,
// its length, the offending character and its position, so RedactsSecret is
// enabled to preserve the operator error on the ze:sensitive leaf.
func ArchivePasswordValidator() yang.CustomValidator {
	return yang.CustomValidator{
		RedactsSecret: true,
		ValidateFn: func(path string, value any) error {
			str, ok := value.(string)
			if !ok {
				return fmt.Errorf("archive password must be a string, got %T", value)
			}
			return validateArchivePassword(archiveEntryName(path), str)
		},
	}
}

func validateArchivePassword(entryName, password string) error {
	// RFC 7617 Section 2: "The user-id and password MUST NOT contain any control characters (see "CTL" in Appendix B.1 of [RFC5234])."
	if _, found := firstControlRune(password); found {
		var fix textbuf.Buffer
		appendArchiveSet(&fix, entryName, archiveLeafPassword, "<the password without control characters>")
		return opererr.New(
			"archive password holds a control character",
			"HTTP Basic authentication forbids control characters in the username and the password (RFC 7617 Section 2), so Ze cannot send this password to any server",
			fix.String(),
		)
	}
	return nil
}

// firstControlRune returns the first Unicode control character (category Cc:
// RFC 5234 CTL %x00-1F and %x7F, plus C1 controls U+0080-U+009F) in s.
func firstControlRune(s string) (rune, bool) {
	for _, r := range s {
		if unicode.IsControl(r) {
			return r, true
		}
	}
	return 0, false
}

func formatControlCodePoint(r rune) string {
	const hex = "0123456789ABCDEF"
	var tb textbuf.Buffer
	tb.Str("U+")
	tb.Byte(hex[(r>>12)&0xF])
	tb.Byte(hex[(r>>8)&0xF])
	tb.Byte(hex[(r>>4)&0xF])
	tb.Byte(hex[r&0xF])
	return tb.String()
}
