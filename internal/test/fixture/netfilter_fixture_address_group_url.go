// Design: docs/architecture/address-group-owner.md -- functional test drivers for URL fetch, refresh, 304 validation, restart, and unfetched commit refusal.
// Related: netfilter_fixture_address_group_url_server.go -- HTTP/HTTPS http.ServeContent publisher and daemon helpers.
// Related: netfilter_fixture_address_group_url_surfaces.go -- show, schemes, and container destination view drivers.
// Related: register_address_group_url.go -- registers every driver defined here.

package fixture

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	agURLGroupDrop        = "drop-list"
	agURLGroupFeed        = "feed"
	agURLTableUpdate      = "fw_agurl1"
	agURLTableRefresh     = "fw_agref"
	agURLTableNotMod      = "fw_ag304"
	agURLTableRestart     = "fw_agurlr"
	agURLTableUnfetched   = "fw_agunref"
	agURLTableSchemes     = "fw_agsch"
	agURLTableContainer   = "fw_agcv"
	agContainerNetName    = "agview"
	agContainerTargetAddr = "10.88.0.2"

	agPrefixV4A = "198.51.100.0/24"
	agPrefixV4B = "192.0.2.0/24"
	agPrefixV4C = "203.0.113.0/24"
	agHostV4    = "198.51.100.7"
	agPrefixV6A = "2001:db8:bad::/48"

	agOutcomeUpdated            = "updated"
	agOutcomeUnchanged          = "unchanged"
	agOutcomeRevalidateMismatch = "revalidate-mismatch"
	agOutcomeFailedTransport    = "failed-transport"

	agDoctorPortBlocked       = "doctor-container-port-blocked"
	agDoctorPortIndeterminate = "doctor-container-port-policy-indeterminate"

	agPathDrop = "/drop.txt"
	agPathFeed = "/feed.txt"
	agPathList = "/list.txt"

	agNameDrop = "drop.txt"
	agNameFeed = "feed.txt"
	agNameList = "list.txt"
)

// addressGroupURLUpdate proves AC-1 end-to-end: a URL-sourced policy
// address-group fetches an IPv4+IPv6 list over HTTP, persists it, lowers
// pg4_drop-list and pg6_drop-list into nftables, and reports members and
// outcome in `show policy address-group drop-list | json`.
func addressGroupURLUpdate(ctx context.Context, args []string) error {
	sshPort, err := parseSSHPortArg(args, 0, "usage: plugin/address-group-url-update <ssh-port>")
	if err != nil {
		return err
	}
	pub := newAddressGroupHTTPPublisher()
	defer pub.close()

	pub.setResource(agPathDrop, addressGroupURLResource{
		name: agNameDrop,
		body: []byte("# blocklist fixture\n" + agPrefixV4A + "\n" + agPrefixV6A + "\n"),
		etag: `"drop-v1"`,
	})

	workDir, err := filepath.Abs("ag-url-update")
	if err != nil {
		return err
	}
	cfg := agURLFirewallConfig(sshPort, agURLTableUpdate, agURLGroupDrop, pub.url(agPathDrop), false)
	d, err := startAddressGroupURLDaemon(ctx, workDir, "url-update.conf", cfg, sshPort, nil)
	if err != nil {
		return err
	}
	defer d.stop()

	var v4Set, v6Set string
	if !Poll(ctx, agURLPollAttempts, agURLPollDelay, func() bool {
		out4, err4 := addressGroupSetRead(ctx, agURLTableUpdate, agURLGroupDrop)
		// refuse-by-default: guards Poll -- an unreadable IPv4 set cannot prove the prefix reached nftables.
		if err4 != nil {
			return false
		}
		out6, err6 := addressGroupSetReadV6(ctx, agURLTableUpdate, agURLGroupDrop)
		// refuse-by-default: guards Poll -- an unreadable IPv6 set cannot prove the prefix reached nftables.
		if err6 != nil {
			return false
		}
		v4Set = out4
		v6Set = out6
		return strings.Contains(out4, agPrefixV4A) && strings.Contains(out6, agPrefixV6A)
	}) {
		var tb textbuf.Buffer
		tb.Str("nftables sets never held expected prefixes\nv4:\n").Str(v4Set).
			Str("\nv6:\n").Str(v6Set).Str("\ndaemon log:\n").Str(d.logContents())
		return errors.New(tb.String())
	}

	rows, rawShow, err := d.showGroups(ctx, " "+agURLGroupDrop)
	if err != nil {
		return err
	}
	if len(rows) != 1 {
		var tb textbuf.Buffer
		tb.Str("expected 1 show row for ").Str(agURLGroupDrop).Str(", got ").Int(int64(len(rows)))
		return errors.New(tb.String())
	}
	row := rows[0]
	if row.Source != "url" {
		return errors.New("expected source url, got " + row.Source)
	}
	if row.MembersIPv4 != 1 {
		var tb textbuf.Buffer
		tb.Str("expected members-ipv4=1, got ").Int(int64(row.MembersIPv4))
		return errors.New(tb.String())
	}
	if row.MembersIPv6 != 1 {
		var tb textbuf.Buffer
		tb.Str("expected members-ipv6=1, got ").Int(int64(row.MembersIPv6))
		return errors.New(tb.String())
	}
	if row.LastOutcome != agOutcomeUpdated {
		return errors.New("expected last-outcome updated, got " + row.LastOutcome)
	}
	if row.FetchedAt == "" {
		return errors.New("expected non-empty fetched-at in show output")
	}

	var out textbuf.Buffer
	out.Str(v4Set).Byte('\n').Str(v6Set).Byte('\n').Str(rawShow).Byte('\n')
	out.Str("OK: address-group-url-update verified nftables sets and show output\n")
	return out.StdOut()
}

// addressGroupURLRefreshFollowed proves AC-2 in both in-process and forked
// modes: updating the published HTTP list and triggering a refresh replaces
// nftables set elements without any configuration commit.
func addressGroupURLRefreshFollowed(ctx context.Context, args []string) error {
	sshPort, err := parseSSHPortArg(args, 0, "usage: plugin/address-group-url-refresh-followed <ssh-port>")
	if err != nil {
		return err
	}
	pub := newAddressGroupHTTPPublisher()
	defer pub.close()

	for _, mode := range []struct {
		label  string
		forked bool
	}{
		{label: "internal", forked: false},
		{label: "forked", forked: true},
	} {
		if err := runAddressGroupRefreshPass(ctx, pub, sshPort, mode.label, mode.forked); err != nil {
			var tb textbuf.Buffer
			tb.Str("mode ").Str(mode.label).Str(": ").Err(err)
			return errors.New(tb.String())
		}
	}

	var out textbuf.Buffer
	out.Str("OK: address-group-url-refresh-followed verified internal and forked\n")
	return out.StdOut()
}

func runAddressGroupRefreshPass(
	ctx context.Context,
	pub *addressGroupURLPublisher,
	sshPort, label string,
	forked bool,
) error {
	pub.setResource(agPathDrop, addressGroupURLResource{
		name: agNameDrop,
		body: []byte(agPrefixV4B + "\n" + agHostV4 + "\n"),
		etag: `"refresh-v1"`,
	})

	workDir, err := filepath.Abs("ag-url-refresh-" + label)
	if err != nil {
		return err
	}
	cfg := agURLFirewallConfig(sshPort, agURLTableRefresh, agURLGroupDrop, pub.url(agPathDrop), forked)
	d, err := startAddressGroupURLDaemon(ctx, workDir, "refresh-"+label+".conf", cfg, sshPort, nil)
	if err != nil {
		return err
	}
	defer d.stop()

	var initialSet string
	if !Poll(ctx, agURLPollAttempts, agURLPollDelay, func() bool {
		out4, readErr := addressGroupSetRead(ctx, agURLTableRefresh, agURLGroupDrop)
		// refuse-by-default: guards Poll -- an unreadable set cannot prove initial prefixes arrived.
		if readErr != nil {
			return false
		}
		initialSet = out4
		return strings.Contains(out4, agPrefixV4B) && strings.Contains(out4, agHostV4)
	}) {
		var tb textbuf.Buffer
		tb.Str("initial prefixes never reached nftables:\n").Str(initialSet).Str("\nlog:\n").Str(d.logContents())
		return errors.New(tb.String())
	}

	beforeReload, err := d.reloadStatus(ctx)
	if err != nil {
		return err
	}

	// Replace 192.0.2.0/24 with 203.0.113.0/24 while keeping 198.51.100.7.
	pub.setResource(agPathDrop, addressGroupURLResource{
		name: agNameDrop,
		body: []byte(agPrefixV4C + "\n" + agHostV4 + "\n"),
		etag: `"refresh-v2"`,
	})
	if _, err := d.cli(ctx, agUpdateGroupCmd+agURLGroupDrop+addressGroupJSONPipe); err != nil {
		return err
	}

	var updatedSet string
	if !Poll(ctx, agURLPollAttempts, agURLPollDelay, func() bool {
		out4, readErr := addressGroupSetRead(ctx, agURLTableRefresh, agURLGroupDrop)
		// refuse-by-default: guards Poll -- an unreadable set cannot prove the refreshed prefix landed.
		if readErr != nil {
			return false
		}
		updatedSet = out4
		return strings.Contains(out4, agPrefixV4C) &&
			strings.Contains(out4, agHostV4) &&
			!strings.Contains(out4, agPrefixV4B)
	}) {
		var tb textbuf.Buffer
		tb.Str("refreshed prefixes never replaced initial set:\n").Str(updatedSet).Str("\nlog:\n").Str(d.logContents())
		return errors.New(tb.String())
	}

	afterReload, err := d.reloadStatus(ctx)
	if err != nil {
		return err
	}
	if afterReload.Generation != beforeReload.Generation {
		var tb textbuf.Buffer
		tb.Str("config reload generation changed during live refresh: before=").Int(beforeReload.Generation).
			Str(" after=").Int(afterReload.Generation)
		return errors.New(tb.String())
	}

	d.stop()
	if err := agWaitTableAbsent(ctx, agURLTableRefresh); err != nil {
		return err
	}

	var out textbuf.Buffer
	out.Str("pass ").Str(label).Str(" followed refresh:\n").Str(updatedSet).Byte('\n')
	return out.StdOut()
}

// addressGroupURLNotModified proves AC-7 and AC-8 against an http.ServeContent
// publisher: first fetches carry no validators, subsequent fetches send exact
// stored ETag / Last-Modified headers (independently and together), a matching
// 304 updates Last-Modified and validated-at without changing the dataset, and
// a mismatched 304 triggers one immediate unconditional GET while keeping
// enforced firewall members intact.
func addressGroupURLNotModified(ctx context.Context, args []string) error {
	sshPort, err := parseSSHPortArg(args, 0, "usage: plugin/address-group-url-not-modified <ssh-port>")
	if err != nil {
		return err
	}
	pub := newAddressGroupHTTPPublisher()
	defer pub.close()

	const (
		pathETag    = "/etag-only.txt"
		pathLastMod = "/lastmod-only.txt"
		pathBoth    = "/both.txt"

		groupETag    = "g-etag"
		groupLastMod = "g-lastmod"
		groupBoth    = "g-both"

		nameBoth    = "both.txt"
		etagOnlyVal = `"etag-v1"`
		etagBothA   = `"both-a"`
		etagBothB   = `"both-b"`
	)

	t1 := time.Date(2026, time.January, 15, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, time.January, 15, 11, 0, 0, 0, time.UTC)
	t1HTTP := t1.UTC().Format(http.TimeFormat)
	t2HTTP := t2.UTC().Format(http.TimeFormat)

	pub.setResource(pathETag, addressGroupURLResource{
		name: "etag-only.txt",
		body: []byte(agPrefixV4A + "\n"),
		etag: etagOnlyVal,
	})
	pub.setResource(pathLastMod, addressGroupURLResource{
		name:    "lastmod-only.txt",
		body:    []byte(agPrefixV4B + "\n"),
		modTime: t1,
	})
	pub.setResource(pathBoth, addressGroupURLResource{
		name:    nameBoth,
		body:    []byte(agPrefixV4C + "\n"),
		etag:    etagBothA,
		modTime: t1,
	})

	var cfg textbuf.Buffer
	cfg.Str(agBaseSystemAndSSH(sshPort, false))
	cfg.Str("policy {\n")
	cfg.Str("\taddress-group ").Str(groupETag).Str(" { url \"").Str(pub.url(pathETag)).Str("\"; source-address auto; }\n")
	cfg.Str("\taddress-group ").Str(groupLastMod).Str(" { url \"").Str(pub.url(pathLastMod)).Str("\"; source-address auto; }\n")
	cfg.Str("\taddress-group ").Str(groupBoth).Str(" { url \"").Str(pub.url(pathBoth)).Str("\"; source-address auto; }\n")
	cfg.Str("}\n")
	cfg.Str(agFirewallTableBlock(agURLTableNotMod, groupBoth))

	workDir, err := filepath.Abs("ag-url-not-modified")
	if err != nil {
		return err
	}
	d, err := startAddressGroupURLDaemon(ctx, workDir, "not-modified.conf", cfg.String(), sshPort, nil)
	if err != nil {
		return err
	}
	defer d.stop()

	if !Poll(ctx, agURLPollAttempts, agURLPollDelay, func() bool {
		rows, _, showErr := d.showGroups(ctx, "")
		// refuse-by-default: guards Poll -- unread show output cannot prove initial fetch completed.
		if showErr != nil {
			return false
		}
		ready := 0
		for i := range rows {
			r := &rows[i]
			if r.MembersIPv4 == 1 && r.FetchedAt != "" {
				ready++
			}
		}
		if ready != 3 {
			return false
		}
		return addressGroupSetHolds(ctx, agURLTableNotMod, groupBoth, agPrefixV4C)
	}) {
		var tb textbuf.Buffer
		tb.Str("initial fetches for conditional-GET groups did not complete\nlog:\n").Str(d.logContents())
		return errors.New(tb.String())
	}

	// Verify first request to every route carried neither conditional header (AC-8).
	for _, route := range []string{pathETag, pathLastMod, pathBoth} {
		reqs := pub.requestsFor(route)
		if len(reqs) == 0 {
			return errors.New("expected initial GET on " + route + ", saw none")
		}
		if reqs[0].IfNoneMatch != "" {
			return errors.New("initial GET on " + route + " unexpectedly sent If-None-Match: " + reqs[0].IfNoneMatch)
		}
		if reqs[0].IfModifiedSince != "" {
			return errors.New("initial GET on " + route + " unexpectedly sent If-Modified-Since: " + reqs[0].IfModifiedSince)
		}
	}

	// Advance Last-Modified on /both.txt while keeping ETag "both-a" so ServeContent
	// returns 304 Not Modified with ETag "both-a" and Last-Modified: t2 (AC-7).
	pub.setResource(pathBoth, addressGroupURLResource{
		name:    nameBoth,
		body:    []byte(agPrefixV4C + "\n"),
		etag:    etagBothA,
		modTime: t2,
	})
	pub.clearRequests()

	for _, group := range []string{groupETag, groupLastMod, groupBoth} {
		if _, err := d.cli(ctx, agUpdateGroupCmd+group+addressGroupJSONPipe); err != nil {
			return err
		}
	}

	if err := assertSingleConditionalRequest(pub, pathETag, etagOnlyVal, "", http.StatusNotModified); err != nil {
		return err
	}
	if err := assertSingleConditionalRequest(pub, pathLastMod, "", t1HTTP, http.StatusNotModified); err != nil {
		return err
	}
	if err := assertSingleConditionalRequest(pub, pathBoth, etagBothA, t1HTTP, http.StatusNotModified); err != nil {
		return err
	}

	bothRows, rawBoth, err := d.showGroups(ctx, " "+groupBoth)
	if err != nil {
		return err
	}
	if len(bothRows) != 1 {
		return errors.New("expected 1 row for g-both after matching 304: " + rawBoth)
	}
	if bothRows[0].LastOutcome != agOutcomeUnchanged {
		return errors.New("expected g-both last-outcome unchanged after matching 304, got " + bothRows[0].LastOutcome)
	}
	if bothRows[0].ValidatedAt == "" {
		return errors.New("expected non-empty validated-at after matching 304")
	}

	// AC-7 part 2: server answers 304 with mismatched ETag "both-b".
	// Owner must send the updated Last-Modified t2 on the conditional request,
	// detect the mismatch, issue one immediate unconditional GET (no validators),
	// record revalidate-mismatch, and keep enforced nftables members intact.
	pub.setResource(pathBoth, addressGroupURLResource{
		name:            nameBoth,
		body:            []byte(agPrefixV4C + "\n"),
		etag:            etagBothA,
		modTime:         t2,
		mismatch304ETag: etagBothB,
	})
	pub.clearRequests()

	if _, err := d.cli(ctx, agUpdateGroupCmd+groupBoth+addressGroupJSONPipe); err != nil {
		return err
	}

	mismatchReqs := pub.requestsFor(pathBoth)
	if len(mismatchReqs) != 2 {
		var tb textbuf.Buffer
		tb.Str("expected 2 requests on mismatched 304 (conditional + unconditional retry), got ").Int(int64(len(mismatchReqs)))
		return errors.New(tb.String())
	}
	if err := assertHTTPRequest(pathBoth+"[0]", mismatchReqs[0], etagBothA, t2HTTP, http.StatusNotModified); err != nil {
		return err
	}
	if err := assertHTTPRequest(pathBoth+"[1]", mismatchReqs[1], "", "", http.StatusOK); err != nil {
		return err
	}

	afterRows, rawAfter, err := d.showGroups(ctx, " "+groupBoth)
	if err != nil {
		return err
	}
	if len(afterRows) != 1 {
		return errors.New("expected 1 row for g-both after mismatched 304: " + rawAfter)
	}
	if afterRows[0].LastOutcome != agOutcomeRevalidateMismatch {
		return errors.New("expected g-both last-outcome revalidate-mismatch, got " + afterRows[0].LastOutcome)
	}
	if !addressGroupSetHolds(ctx, agURLTableNotMod, groupBoth, agPrefixV4C) {
		return errors.New("g-both nftables set lost enforced prefix across mismatched 304")
	}

	var out textbuf.Buffer
	out.Str("OK: address-group-url-not-modified verified validators, 304 header refresh, and revalidate-mismatch retry\n")
	return out.StdOut()
}

func assertSingleConditionalRequest(pub *addressGroupURLPublisher, path, wantINM, wantIMS string, wantStatus int) error {
	reqs := pub.requestsFor(path)
	if len(reqs) != 1 {
		var tb textbuf.Buffer
		tb.Str("expected 1 request on ").Str(path).Str(", got ").Int(int64(len(reqs)))
		return errors.New(tb.String())
	}
	return assertHTTPRequest(path, reqs[0], wantINM, wantIMS, wantStatus)
}

func assertHTTPRequest(label string, got addressGroupHTTPRequest, wantINM, wantIMS string, wantStatus int) error {
	if got.IfNoneMatch != wantINM {
		var tb textbuf.Buffer
		tb.Str(label).Str(": If-None-Match=").Quoted(got.IfNoneMatch).Str(", want ").Quoted(wantINM)
		return errors.New(tb.String())
	}
	if got.IfModifiedSince != wantIMS {
		var tb textbuf.Buffer
		tb.Str(label).Str(": If-Modified-Since=").Quoted(got.IfModifiedSince).Str(", want ").Quoted(wantIMS)
		return errors.New(tb.String())
	}
	if got.Status != wantStatus {
		var tb textbuf.Buffer
		tb.Str(label).Str(": status=").Int(int64(got.Status)).Str(", want ").Int(int64(wantStatus))
		return errors.New(tb.String())
	}
	return nil
}

// addressGroupRestartKeepsMembers proves AC-13: after populating a URL address
// group on disk, stopping the daemon, and shutting down the HTTP publisher so
// it is unreachable, a second daemon start programs the stored IPv4 and IPv6
// members from disk into nftables.
func addressGroupRestartKeepsMembers(ctx context.Context, args []string) error {
	sshPort, err := parseSSHPortArg(args, 0, "usage: plugin/address-group-restart-keeps-members <ssh-port>")
	if err != nil {
		return err
	}
	pub := newAddressGroupHTTPPublisher()
	pubClosed := false
	defer func() {
		if !pubClosed {
			pub.close()
		}
	}()

	pub.setResource(agPathDrop, addressGroupURLResource{
		name: agNameDrop,
		body: []byte(agPrefixV4A + "\n" + agPrefixV6A + "\n"),
		etag: `"persist-v1"`,
	})

	workDir, err := filepath.Abs("ag-url-restart")
	if err != nil {
		return err
	}
	cfg := agURLFirewallConfig(sshPort, agURLTableRestart, agURLGroupDrop, pub.url(agPathDrop), false)

	first, err := startAddressGroupURLDaemon(ctx, workDir, "restart.conf", cfg, sshPort, nil)
	if err != nil {
		return err
	}
	if !Poll(ctx, agURLPollAttempts, agURLPollDelay, func() bool {
		return addressGroupSetHolds(ctx, agURLTableRestart, agURLGroupDrop, agPrefixV4A) &&
			addressGroupSetV6Holds(ctx, agURLTableRestart, agURLGroupDrop, agPrefixV6A)
	}) {
		logText := first.logContents()
		first.stop()
		return errors.New("first start never programmed URL group sets\nlog:\n" + logText)
	}
	first.stop()

	if err := agWaitTableAbsent(ctx, agURLTableRestart); err != nil {
		return err
	}

	// Shut down the HTTP publisher so the second start cannot download anything.
	pub.close()
	pubClosed = true

	second, err := startAddressGroupURLDaemon(ctx, workDir, "restart.conf", cfg, sshPort, nil)
	if err != nil {
		return err
	}
	defer second.stop()

	var v4Set, v6Set string
	if !Poll(ctx, agURLPollAttempts, agURLPollDelay, func() bool {
		out4, err4 := addressGroupSetRead(ctx, agURLTableRestart, agURLGroupDrop)
		// refuse-by-default: guards Poll -- an unreadable IPv4 set cannot prove stored members survived restart.
		if err4 != nil {
			return false
		}
		out6, err6 := addressGroupSetReadV6(ctx, agURLTableRestart, agURLGroupDrop)
		// refuse-by-default: guards Poll -- an unreadable IPv6 set cannot prove stored members survived restart.
		if err6 != nil {
			return false
		}
		v4Set = out4
		v6Set = out6
		return strings.Contains(out4, agPrefixV4A) && strings.Contains(out6, agPrefixV6A)
	}) {
		return errors.New("second start did not program stored members with publisher unreachable\nlog:\n" + second.logContents())
	}

	var out textbuf.Buffer
	out.Str(v4Set).Byte('\n').Str(v6Set).Byte('\n')
	out.Str("OK: address-group-restart-keeps-members programmed stored prefixes with publisher down\n")
	return out.StdOut()
}

// addressGroupUnfetchedRefused proves AC-12: an unfetched URL address group
// commits cleanly on its own, while a subsequent live config reload adding a
// firewall term naming `@feed` is refused naming `feed` and
// `update policy address-group feed`, leaving the table unprogrammed.
func addressGroupUnfetchedRefused(ctx context.Context, args []string) error {
	sshPort, err := parseSSHPortArg(args, 0, "usage: plugin/address-group-unfetched-refused <ssh-port>")
	if err != nil {
		return err
	}
	pub := newAddressGroupHTTPPublisher()
	defer pub.close()

	pub.setResource(agPathFeed, addressGroupURLResource{
		statusOverride: http.StatusServiceUnavailable,
	})

	workDir, err := filepath.Abs("ag-url-unfetched")
	if err != nil {
		return err
	}

	baseCfg := agUnfetchedConfig(sshPort, pub.url(agPathFeed), false)
	d, err := startAddressGroupURLDaemon(ctx, workDir, "unfetched.conf", baseCfg, sshPort, nil)
	if err != nil {
		return err
	}
	defer d.stop()

	if !Poll(ctx, agURLPollAttempts, agURLPollDelay, func() bool {
		rows, _, showErr := d.showGroups(ctx, " "+agURLGroupFeed)
		// refuse-by-default: guards Poll -- show must answer before reload attempts verification.
		if showErr != nil {
			return false
		}
		return len(rows) == 1 && rows[0].MembersIPv4 == 0 && rows[0].FetchedAt == ""
	}) {
		return errors.New("unfetched feed group never reported ready empty state\nlog:\n" + d.logContents())
	}

	candidateCfg := agUnfetchedConfig(sshPort, pub.url(agPathFeed), true)
	st, err := d.reloadConfig(ctx, candidateCfg)
	if err != nil {
		return err
	}
	if st.LastOutcome != "failed" {
		return errors.New("expected live reload referencing unfetched @feed to fail, got outcome=" + st.LastOutcome)
	}

	logText := d.logContents()
	reloadDetail, _ := d.cliOnce(ctx, "show system reload | json")
	combined := logText + "\n" + reloadDetail
	wantFix := agUpdateGroupCmd + agURLGroupFeed
	if !strings.Contains(combined, wantFix) {
		var tb textbuf.Buffer
		tb.Str("reload refusal did not name ").Quoted(wantFix).Str("\ncombined:\n").Str(combined)
		return errors.New(tb.String())
	}

	absent, err := addressGroupTableAbsent(ctx, addressGroupTablePrefix+agURLTableUnfetched)
	if err != nil {
		return err
	}
	if !absent {
		return errors.New("refused firewall table " + agURLTableUnfetched + " was programmed in kernel")
	}

	var out textbuf.Buffer
	out.Str("OK: address-group-unfetched-refused rejected @feed commit naming ").Str(wantFix).Byte('\n')
	return out.StdOut()
}

func agUnfetchedConfig(sshPort, rawURL string, includeFeedTable bool) string {
	var tb textbuf.Buffer
	tb.Str(agBaseSystemAndSSH(sshPort, false))
	tb.Str("policy {\n")
	tb.Str("\taddress-group ").Str(agURLGroupFeed).Str(" {\n")
	tb.Str("\t\turl \"").Str(rawURL).Str("\";\n")
	tb.Str("\t\tsource-address auto;\n")
	tb.Str("\t\tretry-interval 60;\n")
	tb.Str("\t}\n")
	tb.Str("}\n")
	tb.Str("firewall {\n")
	tb.Str("\tbackend kernel;\n")
	tb.Str("\ttable fw_agbase {\n")
	tb.Str("\t\tfamily inet;\n")
	tb.Str("\t\tchain input {\n")
	tb.Str("\t\t\ttype filter;\n\t\t\thook input;\n\t\t\tpriority 1;\n\t\t\tpolicy accept;\n")
	tb.Str("\t\t\tterm allow-lo { when { input-interface lo; } then { accept; } }\n")
	tb.Str("\t\t}\n")
	tb.Str("\t}\n")
	if includeFeedTable {
		tb.Str("\ttable ").Str(agURLTableUnfetched).Str(" {\n")
		tb.Str("\t\tfamily inet;\n")
		tb.Str("\t\tchain input {\n")
		tb.Str("\t\t\ttype filter;\n\t\t\thook input;\n\t\t\tpriority 0;\n\t\t\tpolicy accept;\n")
		tb.Str("\t\t\tterm drop-feed { when { source-address @").Str(agURLGroupFeed).Str("; } then { drop; } }\n")
		tb.Str("\t\t}\n")
		tb.Str("\t}\n")
	}
	tb.Str("}\n")
	return tb.String()
}

func agURLFirewallConfig(sshPort, table, group, rawURL string, forked bool) string {
	var tb textbuf.Buffer
	tb.Str(agBaseSystemAndSSH(sshPort, false))
	if forked {
		tb.Str("bus {\n")
		tb.Str("\tendpoint address-group {\n")
		tb.Str("\t\tinternal address-group;\n")
		tb.Str("\t\tprocess separate;\n")
		tb.Str("\t}\n")
		tb.Str("}\n")
	}
	tb.Str("policy {\n")
	tb.Str("\taddress-group ").Str(group).Str(" {\n")
	tb.Str("\t\turl \"").Str(rawURL).Str("\";\n")
	tb.Str("\t\tsource-address auto;\n")
	tb.Str("\t}\n")
	tb.Str("}\n")
	tb.Str(agFirewallTableBlock(table, group))
	return tb.String()
}

func agFirewallTableBlock(table, group string) string {
	var tb textbuf.Buffer
	tb.Str("firewall {\n")
	tb.Str("\tbackend kernel;\n")
	tb.Str("\ttable ").Str(table).Str(" {\n")
	tb.Str("\t\tfamily inet;\n")
	tb.Str("\t\tchain input {\n")
	tb.Str("\t\t\ttype filter;\n")
	tb.Str("\t\t\thook input;\n")
	tb.Str("\t\t\tpriority 0;\n")
	tb.Str("\t\t\tpolicy accept;\n")
	tb.Str("\t\t\tterm drop-sourced {\n")
	tb.Str("\t\t\t\twhen { source-address @").Str(group).Str("; }\n")
	tb.Str("\t\t\t\tthen { drop; }\n")
	tb.Str("\t\t\t}\n")
	tb.Str("\t\t}\n")
	tb.Str("\t}\n")
	tb.Str("}\n")
	return tb.String()
}
