// Design: docs/architecture/testing/interop.md -- URL-sourced policy address group against nginx over trusted HTTPS.
// Related: check_address_group_url_nginx_predicate.go -- pure parsers and verdicts for nginx logs, Ze show/update JSON, and nft sets.
// Related: prepare_address_group_url_nginx.go -- nginx peer and ephemeral IP-SAN TLS preparation.
// Related: register_address_group_url_nginx.go -- checker registration.
package bgp

import (
	"context"
	"errors"
	"net/netip"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	scenarioAddressGroupURLNginx = "address-group-url-nginx"

	nftObjectSet             = "set"
	addressGroupKernelTable  = "ze_wan"
	addressGroupSetV4        = "pg4_" + addressGroupDropListName
	addressGroupSetV6        = "pg6_" + addressGroupDropListName
	addressGroupShowCommand  = "show policy address-group " + addressGroupDropListName
	addressGroupUpdateCmd    = "update policy address-group " + addressGroupDropListName
	addressGroupWaitTimeout  = 30 * time.Second
	addressGroupPollInterval = time.Second

	// nginxReplaceV2Command atomically swaps drop-v2.txt into /srv/lists/drop.txt
	// with an explicitly bumped UTC mtime (2026-01-02 00:00:00 UTC vs v1's
	// 2026-01-01 00:00:00 UTC) so both size and mtime change for nginx's
	// ETag (ngx_http_set_etag) and if_modified_since exact check.
	nginxReplaceV2Command = "cp " + nginxListV2Target + " " + nginxListLivePath + ".tmp" +
		" && chmod 0644 " + nginxListLivePath + ".tmp" +
		" && TZ=UTC touch -t 202601020000.00 " + nginxListLivePath + ".tmp" +
		" && mv " + nginxListLivePath + ".tmp " + nginxListLivePath
)

var (
	addressGroupV1IPv4 = []netip.Prefix{
		netip.MustParsePrefix("192.0.2.0/24"),
		netip.MustParsePrefix("198.51.100.7/32"),
	}
	addressGroupV1IPv6 = []netip.Prefix{
		netip.MustParsePrefix("2001:db8:bad::/48"),
	}
	addressGroupV2IPv4 = []netip.Prefix{
		netip.MustParsePrefix("198.18.0.0/24"),
		netip.MustParsePrefix("198.51.100.99/32"),
		netip.MustParsePrefix("203.0.113.0/24"),
	}
	addressGroupV2IPv6 = []netip.Prefix{
		netip.MustParsePrefix("2001:db8:cafe::/48"),
		netip.MustParsePrefix("2001:db8:dead::/48"),
	}
)

// checkAddressGroupURLNginx proves URL-sourced policy address-group interop
// against nginx over trusted HTTPS (`etag on; if_modified_since exact;`):
//
//  1. Initial GET reaches nginx over trusted HTTPS, returns 200 with BOTH ETag
//     and Last-Modified validators, updates `show policy address-group drop-list`,
//     and lowers v1 prefixes into kernel nft sets `pg4_drop-list` and `pg6_drop-list`.
//  2. `update policy address-group drop-list` against unchanged drop.txt sends
//     BOTH `If-None-Match` and `If-Modified-Since` matching the initial response
//     and earns a 304 Not Modified from nginx; `last-outcome` becomes `unchanged`
//     and kernel nft sets remain v1.
//  3. Replacing drop.txt with drop-v2.txt (different size and bumped mtime) and
//     running `update policy address-group drop-list` earns a 200 with new
//     validators from nginx; `last-outcome` becomes `updated` and the
//     kernel nft sets transition to exact v2 prefixes with zero v1 prefixes remaining.
func checkAddressGroupURLNginx(ctx context.Context, check *interoplab.CheckContext) error {
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, scenarioAddressGroupURLNginx, assertion, cause)
	}

	// Assertion 1. Wait for Ze's initial HTTPS fetch of drop-v1.txt to complete.
	if err := waitAddressGroupShow(ctx, check.Lab, addressGroupOutcomeUpd, len(addressGroupV1IPv4), len(addressGroupV1IPv6)); err != nil {
		return fail(1, err)
	}

	// Assertion 2. Verify nginx's initial 200 response sent BOTH ETag and
	// Last-Modified before testing conditional refresh.
	entries, err := readNginxAccessLog(ctx, check.Lab)
	if err != nil {
		return fail(2, err)
	}
	if len(entries) != 1 {
		var tb textbuf.Buffer
		return fail(2, errors.New(tb.Str("expected 1 nginx access log entry after initial fetch, got ").
			Int(int64(len(entries))).String()))
	}
	initial := entries[0]
	if err := nginxInitialGetVerdict(initial); err != nil {
		return fail(2, err)
	}

	// Assertion 3. Wait for kernel nftables sets in inet ze_wan to hold exact v1 prefixes.
	if err := waitAddressGroupNftSets(ctx, check.Lab, addressGroupV1IPv4, addressGroupV1IPv6); err != nil {
		return fail(3, err)
	}

	// Assertion 4. Trigger refresh while drop.txt is unchanged; verify Ze reports unchanged.
	unchangedAnswer, err := runAddressGroupUpdate(ctx, check.Lab)
	if err != nil {
		return fail(4, err)
	}
	if err := addressGroupUpdateVerdict(unchangedAnswer, addressGroupDropListName, addressGroupOutcomeUnch, 0, len(addressGroupV1IPv4), len(addressGroupV1IPv6)); err != nil {
		return fail(4, err)
	}
	showAfter304, err := queryAddressGroupShow(ctx, check.Lab)
	if err != nil {
		return fail(4, err)
	}
	if err := addressGroupShowVerdict(showAfter304, addressGroupOutcomeUnch, len(addressGroupV1IPv4), len(addressGroupV1IPv6)); err != nil {
		return fail(4, err)
	}

	// Assertion 5. Verify nginx logged 304 carrying BOTH If-None-Match and
	// If-Modified-Since, and kernel nft sets still hold exact v1 prefixes.
	entries, err = readNginxAccessLog(ctx, check.Lab)
	if err != nil {
		return fail(5, err)
	}
	if len(entries) != 2 {
		var tb textbuf.Buffer
		return fail(5, errors.New(tb.Str("expected 2 nginx access log entries after conditional refresh, got ").
			Int(int64(len(entries))).String()))
	}
	if err := nginxNotModifiedVerdict(initial, entries[1]); err != nil {
		return fail(5, err)
	}
	if err := requireAddressGroupNftSets(ctx, check.Lab, addressGroupV1IPv4, addressGroupV1IPv6); err != nil {
		return fail(5, err)
	}

	// Assertion 6. Replace /srv/lists/drop.txt with drop-v2.txt (different size
	// and explicitly bumped mtime) and trigger refresh; verify Ze reports updated.
	if _, err := check.Lab.Exec(ctx, peerNginx, []string{grRetentionShell, "-c", nginxReplaceV2Command}, nil); err != nil {
		return fail(6, err)
	}
	updatedAnswer, err := runAddressGroupUpdate(ctx, check.Lab)
	if err != nil {
		return fail(6, err)
	}
	if err := addressGroupUpdateVerdict(updatedAnswer, addressGroupDropListName, addressGroupOutcomeUpd, 1, len(addressGroupV2IPv4), len(addressGroupV2IPv6)); err != nil {
		return fail(6, err)
	}
	showAfter200, err := queryAddressGroupShow(ctx, check.Lab)
	if err != nil {
		return fail(6, err)
	}
	if err := addressGroupShowVerdict(showAfter200, addressGroupOutcomeUpd, len(addressGroupV2IPv4), len(addressGroupV2IPv6)); err != nil {
		return fail(6, err)
	}

	// Assertion 7. Verify nginx logged 200 carrying the prior validators and
	// sending updated ETag and Last-Modified headers.
	entries, err = readNginxAccessLog(ctx, check.Lab)
	if err != nil {
		return fail(7, err)
	}
	if len(entries) != 3 {
		var tb textbuf.Buffer
		return fail(7, errors.New(tb.Str("expected 3 nginx access log entries after replacement refresh, got ").
			Int(int64(len(entries))).String()))
	}
	if err := nginxReplacementGetVerdict(initial, entries[2]); err != nil {
		return fail(7, err)
	}

	// Assertion 8. Wait for kernel nftables sets to hold exact v2 prefixes and
	// zero v1 prefixes.
	if err := waitAddressGroupNftSets(ctx, check.Lab, addressGroupV2IPv4, addressGroupV2IPv6); err != nil {
		return fail(8, err)
	}
	return nil
}

func queryAddressGroupShow(ctx context.Context, lab interoplab.CheckerLab) (addressGroupShowRow, error) {
	command := zeCommand(addressGroupShowCommand)
	output, err := lab.Query(ctx, "ze", command, queryEnvironment("ze", command))
	if err != nil {
		return addressGroupShowRow{}, err
	}
	return parseAddressGroupShowRow(output)
}

func waitAddressGroupShow(ctx context.Context, lab interoplab.CheckerLab, wantOutcome string, wantV4, wantV6 int) error {
	deadline := time.Now().Add(addressGroupWaitTimeout)
	for {
		row, err := queryAddressGroupShow(ctx, lab)
		if err == nil {
			err = addressGroupShowVerdict(row, wantOutcome, wantV4, wantV6)
			if err == nil {
				return nil
			}
		}
		if time.Now().After(deadline) {
			return err
		}
		if sleepErr := sleepContext(ctx, addressGroupPollInterval); sleepErr != nil {
			return sleepErr
		}
	}
}

func runAddressGroupUpdate(ctx context.Context, lab interoplab.CheckerLab) (addressGroupUpdateAnswer, error) {
	command := zeCommand(addressGroupUpdateCmd)
	output, err := lab.Query(ctx, "ze", command, queryEnvironment("ze", command))
	if err != nil {
		return addressGroupUpdateAnswer{}, err
	}
	return parseAddressGroupUpdateAnswer(output)
}

func readNginxAccessLog(ctx context.Context, lab interoplab.CheckerLab) ([]nginxAccessEntry, error) {
	output, err := lab.Query(ctx, peerNginx, []string{cmdCat, nginxAccessLogPath}, nil)
	if err != nil {
		return nil, err
	}
	return parseNginxAccessLog(output)
}

func requireAddressGroupNftSets(ctx context.Context, lab interoplab.CheckerLab, wantV4, wantV6 []netip.Prefix) error {
	v4Out, err := lab.Query(ctx, "ze", []string{cmdNft, "-n", nftActionList, nftObjectSet, nftFamilyInet, addressGroupKernelTable, addressGroupSetV4}, nil)
	if err != nil {
		return err
	}
	if err := nftSetPrefixesVerdict(v4Out, addressGroupSetV4, wantV4); err != nil {
		return err
	}
	v6Out, err := lab.Query(ctx, "ze", []string{cmdNft, "-n", nftActionList, nftObjectSet, nftFamilyInet, addressGroupKernelTable, addressGroupSetV6}, nil)
	if err != nil {
		return err
	}
	return nftSetPrefixesVerdict(v6Out, addressGroupSetV6, wantV6)
}

func waitAddressGroupNftSets(ctx context.Context, lab interoplab.CheckerLab, wantV4, wantV6 []netip.Prefix) error {
	deadline := time.Now().Add(addressGroupWaitTimeout)
	for {
		err := requireAddressGroupNftSets(ctx, lab, wantV4, wantV6)
		if err == nil {
			return nil
		}
		if time.Now().After(deadline) {
			return err
		}
		if sleepErr := sleepContext(ctx, addressGroupPollInterval); sleepErr != nil {
			return sleepErr
		}
	}
}
