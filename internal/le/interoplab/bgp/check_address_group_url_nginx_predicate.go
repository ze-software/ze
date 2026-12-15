// Design: docs/architecture/testing/interop.md -- pure parsers and verdicts for address-group-url-nginx.
// Related: check_address_group_url_nginx.go -- live checker invoking these predicates.
package bgp

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	nginxMethodGET   = "GET"
	nginxDropURI     = "/drop.txt"
	nginxStatusOK    = 200
	nginxStatusNoMod = 304

	addressGroupDropListName = "drop-list"
	addressGroupSourceURL    = "url"
	addressGroupOutcomeUpd   = "updated"
	addressGroupOutcomeUnch  = "unchanged"
)

// nginxAccessEntry is one JSON line emitted by nginx's `interop` log_format.
type nginxAccessEntry struct {
	Method           string `json:"method"`
	URI              string `json:"uri"`
	Status           int    `json:"status"`
	IfNoneMatch      string `json:"if_none_match"`
	IfModifiedSince  string `json:"if_modified_since"`
	SentETag         string `json:"sent_etag"`
	SentLastModified string `json:"sent_last_modified"`
}

// addressGroupShowRow is the subset of `show policy address-group <name>`
// fields judged by the interop checker.
type addressGroupShowRow struct {
	Name        string `json:"name"`
	Source      string `json:"source"`
	MembersIPv4 int    `json:"members-ipv4"`
	MembersIPv6 int    `json:"members-ipv6"`
	FetchedAt   string `json:"fetched-at"`
	ValidatedAt string `json:"validated-at"`
	LastOutcome string `json:"last-outcome"`
}

// addressGroupUpdateAnswer is the JSON object printed by
// `update policy address-group <name>`.
type addressGroupUpdateAnswer struct {
	Group       string `json:"group"`
	Source      string `json:"source"`
	Changed     int    `json:"changed"`
	MembersIPv4 int    `json:"members-ipv4"`
	MembersIPv6 int    `json:"members-ipv6"`
	LastOutcome string `json:"last-outcome"`
}

// parseNginxAccessLog decodes the JSONL access log produced by nginx.
func parseNginxAccessLog(raw string) ([]nginxAccessEntry, error) {
	var entries []nginxAccessEntry
	for line := range strings.SplitSeq(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		var entry nginxAccessEntry
		if err := json.Unmarshal([]byte(trimmed), &entry); err != nil {
			var tb textbuf.Buffer
			return nil, errors.New(tb.Str("malformed nginx access log line ").Quoted(trimmed).Str(": ").Err(err).String())
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

// isStrongQuotedETag reports whether tag is a non-empty strong HTTP entity-tag
// (double-quoted string without the weak W/ prefix), matching nginx's
// ngx_http_set_etag output for static files.
func isStrongQuotedETag(tag string) bool {
	if len(tag) < 3 {
		return false
	}
	if strings.HasPrefix(tag, "W/") {
		return false
	}
	if tag[0] != '"' {
		return false
	}
	return tag[len(tag)-1] == '"'
}

// nginxInitialGetVerdict requires the initial nginx response for /drop.txt to
// be an unconditional 200 carrying BOTH a strong ETag and a Last-Modified header.
func nginxInitialGetVerdict(entry nginxAccessEntry) error {
	var tb textbuf.Buffer
	if entry.Method != nginxMethodGET {
		return errors.New(tb.Str("initial nginx request method ").Quoted(entry.Method).Str(", want ").Quoted(nginxMethodGET).String())
	}
	if entry.URI != nginxDropURI {
		return errors.New(tb.Str("initial nginx request URI ").Quoted(entry.URI).Str(", want ").Quoted(nginxDropURI).String())
	}
	if entry.Status != nginxStatusOK {
		return errors.New(tb.Str("initial nginx response status ").Int(int64(entry.Status)).Str(", want 200").String())
	}
	if entry.IfNoneMatch != "" {
		return errors.New(tb.Str("initial GET unexpectedly carried If-None-Match ").Quoted(entry.IfNoneMatch).String())
	}
	if entry.IfModifiedSince != "" {
		return errors.New(tb.Str("initial GET unexpectedly carried If-Modified-Since ").Quoted(entry.IfModifiedSince).String())
	}
	if !isStrongQuotedETag(entry.SentETag) {
		return errors.New(tb.Str("initial nginx 200 response lacked a strong ETag (got ").Quoted(entry.SentETag).Byte(')').String())
	}
	if strings.TrimSpace(entry.SentLastModified) == "" {
		return errors.New("initial nginx 200 response lacked a Last-Modified header")
	}
	return nil
}

// nginxNotModifiedVerdict requires the conditional refresh against an unchanged
// file to send BOTH stored validators byte-for-byte and earn a 304 from nginx.
func nginxNotModifiedVerdict(initial, refresh nginxAccessEntry) error {
	var tb textbuf.Buffer
	if refresh.Method != nginxMethodGET {
		return errors.New(tb.Str("refresh nginx request method ").Quoted(refresh.Method).Str(", want ").Quoted(nginxMethodGET).String())
	}
	if refresh.URI != nginxDropURI {
		return errors.New(tb.Str("refresh nginx request URI ").Quoted(refresh.URI).Str(", want ").Quoted(nginxDropURI).String())
	}
	if refresh.IfNoneMatch != initial.SentETag {
		return errors.New(tb.Str("conditional GET sent If-None-Match ").Quoted(refresh.IfNoneMatch).
			Str(", want initial ETag ").Quoted(initial.SentETag).String())
	}
	if refresh.IfModifiedSince != initial.SentLastModified {
		return errors.New(tb.Str("conditional GET sent If-Modified-Since ").Quoted(refresh.IfModifiedSince).
			Str(", want initial Last-Modified ").Quoted(initial.SentLastModified).String())
	}
	if refresh.Status != nginxStatusNoMod {
		return errors.New(tb.Str("conditional GET against unchanged file got status ").
			Int(int64(refresh.Status)).Str(", want 304").String())
	}
	return nil
}

// nginxReplacementGetVerdict requires the refresh after replacing drop.txt
// (different size and mtime) to send both stored validators and earn a 200 with
// updated ETag and Last-Modified headers.
func nginxReplacementGetVerdict(initial, replacement nginxAccessEntry) error {
	var tb textbuf.Buffer
	if replacement.Method != nginxMethodGET {
		return errors.New(tb.Str("replacement nginx request method ").Quoted(replacement.Method).Str(", want ").Quoted(nginxMethodGET).String())
	}
	if replacement.URI != nginxDropURI {
		return errors.New(tb.Str("replacement nginx request URI ").Quoted(replacement.URI).Str(", want ").Quoted(nginxDropURI).String())
	}
	if replacement.IfNoneMatch != initial.SentETag {
		return errors.New(tb.Str("replacement GET sent If-None-Match ").Quoted(replacement.IfNoneMatch).
			Str(", want prior ETag ").Quoted(initial.SentETag).String())
	}
	if replacement.IfModifiedSince != initial.SentLastModified {
		return errors.New(tb.Str("replacement GET sent If-Modified-Since ").Quoted(replacement.IfModifiedSince).
			Str(", want prior Last-Modified ").Quoted(initial.SentLastModified).String())
	}
	if replacement.Status != nginxStatusOK {
		return errors.New(tb.Str("replacement GET against modified file got status ").
			Int(int64(replacement.Status)).Str(", want 200").String())
	}
	if !isStrongQuotedETag(replacement.SentETag) {
		return errors.New(tb.Str("replacement nginx 200 response lacked a strong ETag (got ").Quoted(replacement.SentETag).Byte(')').String())
	}
	if replacement.SentETag == initial.SentETag {
		return errors.New(tb.Str("replacement nginx 200 kept the old ETag ").Quoted(replacement.SentETag).String())
	}
	if strings.TrimSpace(replacement.SentLastModified) == "" {
		return errors.New("replacement nginx 200 response lacked a Last-Modified header")
	}
	if replacement.SentLastModified == initial.SentLastModified {
		return errors.New(tb.Str("replacement nginx 200 kept the old Last-Modified ").Quoted(replacement.SentLastModified).String())
	}
	return nil
}

// parseAddressGroupShowRow decodes `show policy address-group drop-list | json`,
// accepting either the piped `{"pipe":[...],"groups":[...]}` document or an
// unwrapped single-row JSON array, and requires exactly one row matching drop-list.
func parseAddressGroupShowRow(output string) (addressGroupShowRow, error) {
	trimmed := bytes.TrimSpace([]byte(output))
	if len(trimmed) == 0 {
		return addressGroupShowRow{}, errors.New("show policy address-group returned empty output")
	}
	var rows []addressGroupShowRow
	if trimmed[0] == '[' {
		if err := json.Unmarshal(trimmed, &rows); err != nil {
			return addressGroupShowRow{}, errors.New("parse show policy address-group array: " + err.Error())
		}
	} else {
		var envelope struct {
			Groups []addressGroupShowRow `json:"groups"`
		}
		if err := json.Unmarshal(trimmed, &envelope); err != nil {
			return addressGroupShowRow{}, errors.New("parse show policy address-group document: " + err.Error())
		}
		rows = envelope.Groups
	}
	if len(rows) != 1 {
		var tb textbuf.Buffer
		return addressGroupShowRow{}, errors.New(tb.Str("show policy address-group returned ").
			Int(int64(len(rows))).Str(" rows, want 1").String())
	}
	if rows[0].Name != addressGroupDropListName {
		var tb textbuf.Buffer
		return addressGroupShowRow{}, errors.New(tb.Str("show policy address-group row name ").
			Quoted(rows[0].Name).Str(", want ").Quoted(addressGroupDropListName).String())
	}
	return rows[0], nil
}

// addressGroupShowVerdict checks a decoded show row against expected source,
// outcome, and family member counts.
func addressGroupShowVerdict(row addressGroupShowRow, wantOutcome string, wantV4, wantV6 int) error {
	var tb textbuf.Buffer
	if row.Source != addressGroupSourceURL {
		return errors.New(tb.Str("group source ").Quoted(row.Source).Str(", want ").Quoted(addressGroupSourceURL).String())
	}
	if row.LastOutcome != wantOutcome {
		return errors.New(tb.Str("group last-outcome ").Quoted(row.LastOutcome).Str(", want ").Quoted(wantOutcome).String())
	}
	if row.MembersIPv4 != wantV4 {
		return errors.New(tb.Str("group members-ipv4 ").Int(int64(row.MembersIPv4)).Str(", want ").Int(int64(wantV4)).String())
	}
	if row.MembersIPv6 != wantV6 {
		return errors.New(tb.Str("group members-ipv6 ").Int(int64(row.MembersIPv6)).Str(", want ").Int(int64(wantV6)).String())
	}
	if strings.TrimSpace(row.FetchedAt) == "" {
		return errors.New("group fetched-at is empty")
	}
	return nil
}

// parseAddressGroupUpdateAnswer decodes `update policy address-group <name> | json`.
func parseAddressGroupUpdateAnswer(output string) (addressGroupUpdateAnswer, error) {
	trimmed := bytes.TrimSpace([]byte(output))
	if len(trimmed) == 0 {
		return addressGroupUpdateAnswer{}, errors.New("update policy address-group returned empty output")
	}
	var answer addressGroupUpdateAnswer
	if err := json.Unmarshal(trimmed, &answer); err != nil {
		return addressGroupUpdateAnswer{}, errors.New("parse update policy address-group answer: " + err.Error())
	}
	return answer, nil
}

// addressGroupUpdateVerdict checks the JSON returned by `update policy address-group`.
func addressGroupUpdateVerdict(answer addressGroupUpdateAnswer, wantGroup, wantOutcome string, wantChanged, wantV4, wantV6 int) error {
	var tb textbuf.Buffer
	if answer.Group != wantGroup {
		return errors.New(tb.Str("update group ").Quoted(answer.Group).Str(", want ").Quoted(wantGroup).String())
	}
	if answer.Source != addressGroupSourceURL {
		return errors.New(tb.Str("update source ").Quoted(answer.Source).Str(", want ").Quoted(addressGroupSourceURL).String())
	}
	if answer.Changed != wantChanged {
		return errors.New(tb.Str("update changed ").Int(int64(answer.Changed)).Str(", want ").Int(int64(wantChanged)).String())
	}
	if answer.LastOutcome != wantOutcome {
		return errors.New(tb.Str("update last-outcome ").Quoted(answer.LastOutcome).Str(", want ").Quoted(wantOutcome).String())
	}
	if answer.MembersIPv4 != wantV4 {
		return errors.New(tb.Str("update members-ipv4 ").Int(int64(answer.MembersIPv4)).Str(", want ").Int(int64(wantV4)).String())
	}
	if answer.MembersIPv6 != wantV6 {
		return errors.New(tb.Str("update members-ipv6 ").Int(int64(answer.MembersIPv6)).Str(", want ").Int(int64(wantV6)).String())
	}
	return nil
}

// parseNftSetElements extracts and canonicalizes every IP prefix or bare host
// address listed inside `elements = { ... }` of `nft -n list set ...`.
func parseNftSetElements(output, setName string) ([]netip.Prefix, error) {
	if !strings.Contains(output, "set "+setName+" {") {
		return nil, errors.New("nft output does not contain set " + setName)
	}
	const marker = "elements = {"
	_, rest, found := strings.Cut(output, marker)
	if !found {
		return nil, errors.New("nft set " + setName + " has no elements block")
	}
	body, _, closed := strings.Cut(rest, "}")
	if !closed {
		return nil, errors.New("nft set " + setName + " has unterminated elements block")
	}
	var prefixes []netip.Prefix
	for token := range strings.SplitSeq(body, ",") {
		item := strings.TrimSpace(token)
		if item == "" {
			continue
		}
		prefix, err := parseNftElementPrefix(item)
		if err != nil {
			return nil, errors.New("nft set " + setName + " element " + item + ": " + err.Error())
		}
		prefixes = append(prefixes, prefix)
	}
	slices.SortFunc(prefixes, comparePrefixes)
	return prefixes, nil
}

func parseNftElementPrefix(item string) (netip.Prefix, error) {
	if strings.Contains(item, "/") {
		p, err := netip.ParsePrefix(item)
		if err != nil {
			return netip.Prefix{}, err
		}
		return p.Masked(), nil
	}
	addr, err := netip.ParseAddr(item)
	if err != nil {
		return netip.Prefix{}, err
	}
	return netip.PrefixFrom(addr, addr.BitLen()), nil
}

func comparePrefixes(a, b netip.Prefix) int {
	if c := a.Addr().Compare(b.Addr()); c != 0 {
		return c
	}
	if a.Bits() < b.Bits() {
		return -1
	}
	if a.Bits() > b.Bits() {
		return 1
	}
	return 0
}

// nftSetPrefixesVerdict requires the kernel set's elements to match want exactly
// (proving every wanted prefix is present and no stale prefix remains).
func nftSetPrefixesVerdict(output, setName string, want []netip.Prefix) error {
	got, err := parseNftSetElements(output, setName)
	if err != nil {
		return err
	}
	expected := slices.Clone(want)
	for i := range expected {
		expected[i] = expected[i].Masked()
	}
	slices.SortFunc(expected, comparePrefixes)
	if !slices.Equal(got, expected) {
		var tb textbuf.Buffer
		tb.Str("nft set ").Str(setName).Str(" elements [")
		writePrefixList(&tb, got)
		tb.Str("], want [")
		writePrefixList(&tb, expected)
		tb.Byte(']')
		return errors.New(tb.String())
	}
	return nil
}

func writePrefixList(tb *textbuf.Buffer, prefixes []netip.Prefix) {
	for i, p := range prefixes {
		if i > 0 {
			tb.Str(", ")
		}
		tb.Str(p.String())
	}
}
