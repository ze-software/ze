// Design: docs/architecture/address-group-owner.md -- functional test drivers for show policy address-group, HTTP/HTTPS schemes, and container destination view.
// Related: netfilter_fixture_address_group_url_server.go -- HTTP/HTTPS http.ServeContent publisher and daemon helpers.
// Related: netfilter_fixture_address_group_url.go -- shared URL address-group constants and config builders.
// Related: register_address_group_url.go -- registers every driver defined here.

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

type agAppliedInterval struct {
	Lo string `json:"lo"`
	Hi string `json:"hi"`
}

type agAppliedTerm struct {
	Chain         string              `json:"chain"`
	Term          string              `json:"term"`
	SourcedGroups []string            `json:"sourced-groups"`
	IntervalsV4   []agAppliedInterval `json:"intervals-v4"`
}

type agAppliedTable struct {
	Table      string          `json:"table"`
	Family     string          `json:"family"`
	HeldBack   bool            `json:"held-back"`
	HeldGroups []string        `json:"held-groups"`
	Terms      []agAppliedTerm `json:"terms"`
}

type agAppliedDestView struct {
	Generation uint32           `json:"generation"`
	Tables     []agAppliedTable `json:"tables"`
}

// addressGroupShowCommand proves AC-24: `show policy address-group | json`
// returns rows for both URL and DNS sourced groups (never static cidr groups)
// with all 10 required fields, default selector matches `| limit name <name>`,
// and an unknown name fails naming the configured sourced groups.
func addressGroupShowCommand(ctx context.Context, args []string) error {
	sshPort, err := parseSSHPortArg(args, 0, "usage: plugin/address-group-show <ssh-port>")
	if err != nil {
		return err
	}
	pub := newAddressGroupHTTPPublisher()
	defer pub.close()

	const (
		groupURL    = "feed-url"
		groupDNS    = "feed-dns"
		groupStatic = "static-only"
		pathURL     = "/feed-url.txt"
	)

	pub.setResource(pathURL, addressGroupURLResource{
		name: "feed-url.txt",
		body: []byte(agPrefixV4A + "\nnot-an-address\n"),
		etag: `"show-v1"`,
	})

	dnsServer, err := startAddressGroupStub()
	if err != nil {
		return err
	}
	defer closeAddressGroupStub(dnsServer)

	var cfg textbuf.Buffer
	cfg.Str(agBaseSystemAndSSH(sshPort, true))
	cfg.Str("policy {\n")
	cfg.Str("\taddress-group ").Str(groupURL).Str(" { url \"").Str(pub.url(pathURL)).Str("\"; source-address auto; }\n")
	cfg.Str("\taddress-group ").Str(groupDNS).Str(" { dns [ ").Str(addressGroupDNSName).Str(" ]; ttl-floor 60; }\n")
	cfg.Str("\taddress-group ").Str(groupStatic).Str(" { cidr [ 10.0.0.0/8 ]; }\n")
	cfg.Str("}\n")

	workDir, err := filepath.Abs("ag-show-cmd")
	if err != nil {
		return err
	}
	d, err := startAddressGroupURLDaemon(ctx, workDir, "show.conf", cfg.String(), sshPort, nil)
	if err != nil {
		return err
	}
	defer d.stop()

	if !Poll(ctx, agURLPollAttempts, agURLPollDelay, func() bool {
		rows, _, showErr := d.showGroups(ctx, "")
		// refuse-by-default: guards Poll -- unread show output cannot prove both sourced groups populated.
		if showErr != nil {
			return false
		}
		ready := 0
		for i := range rows {
			r := &rows[i]
			if r.MembersIPv4 >= 1 && r.FetchedAt != "" {
				ready++
			}
		}
		return ready == 2
	}) {
		return errors.New("sourced groups never populated for show test\nlog:\n" + d.logContents())
	}

	// Trigger one failed URL refresh so `stale-since` is populated alongside the
	// other 9 fields while keeping last-good members.
	pub.setResource(pathURL, addressGroupURLResource{statusOverride: http.StatusServiceUnavailable})
	_, _ = d.cliOnce(ctx, agUpdateGroupCmd+groupURL+addressGroupJSONPipe) // expected fetch failure marks group stale

	allRows, rawAll, err := d.showGroups(ctx, "")
	if err != nil {
		return err
	}
	if len(allRows) != 2 {
		var tb textbuf.Buffer
		tb.Str("expected exactly 2 sourced rows (no static group), got ").Int(int64(len(allRows))).Str(": ").Str(rawAll)
		return errors.New(tb.String())
	}
	if strings.Contains(rawAll, groupStatic) {
		return errors.New("static cidr-only group appeared in show policy address-group output: " + rawAll)
	}

	if err := assertShowHasAllRequiredFields(rawAll, groupURL, groupDNS); err != nil {
		return err
	}

	bySelector, _, err := d.showGroups(ctx, " "+groupURL)
	if err != nil {
		return err
	}
	byLimit, _, err := d.showGroups(ctx, " | limit name "+groupURL)
	if err != nil {
		return err
	}
	if err := assertShowSelectorMatchesLimit(bySelector, byLimit); err != nil {
		return err
	}

	unknownOut, unknownErr := d.cliOnce(ctx, agShowGroupCmd+" nosuch"+addressGroupJSONPipe)
	if unknownErr == nil {
		return errors.New("show policy address-group nosuch unexpectedly succeeded: " + unknownOut)
	}
	if !strings.Contains(unknownOut, groupDNS) {
		return errors.New("unknown group refusal did not list " + groupDNS + ": " + unknownOut)
	}
	if !strings.Contains(unknownOut, groupURL) {
		return errors.New("unknown group refusal did not list " + groupURL + ": " + unknownOut)
	}

	var out textbuf.Buffer
	out.Str(rawAll).Byte('\n')
	out.Str("OK: address-group-show verified all 10 fields, selector parity, and unknown-name refusal\n")
	return out.StdOut()
}

func assertShowHasAllRequiredFields(rawAll, groupURL, groupDNS string) error {
	trimmed := strings.TrimSpace(rawAll)
	var rows []map[string]any
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal([]byte(trimmed), &rows); err != nil {
			return err
		}
	} else {
		var decodedAll struct {
			Groups []map[string]any `json:"groups"`
		}
		if err := json.Unmarshal([]byte(trimmed), &decodedAll); err != nil {
			return err
		}
		rows = decodedAll.Groups
	}
	requiredFields := []string{
		fieldName, fieldSource, "members-ipv4", "members-ipv6",
		"fetched-at", "validated-at", "last-outcome", "next-attempt",
		"stale-since", "unparsed-lines",
	}
	checkedURL := false
	checkedDNS := false
	for _, m := range rows {
		name, _ := m["name"].(string)
		switch name {
		case groupURL:
			checkedURL = true
			for _, field := range requiredFields {
				if _, ok := m[field]; !ok {
					return errors.New("show row for " + groupURL + " missing required field " + field + ": " + rawAll)
				}
			}
		case groupDNS:
			checkedDNS = true
		}
	}
	if !checkedURL {
		return errors.New("show policy address-group missing " + groupURL + ": " + rawAll)
	}
	if !checkedDNS {
		return errors.New("show policy address-group missing " + groupDNS + ": " + rawAll)
	}
	return nil
}

func assertShowSelectorMatchesLimit(bySelector, byLimit []agShowRow) error {
	if len(bySelector) != 1 {
		return errors.New("default selector did not return exactly 1 row")
	}
	if len(byLimit) != 1 {
		return errors.New("| limit name did not return exactly 1 row")
	}
	if bySelector[0].Name != byLimit[0].Name {
		return errors.New("default selector name differed from | limit name")
	}
	if bySelector[0].Source != byLimit[0].Source {
		return errors.New("default selector source differed from | limit name")
	}
	if bySelector[0].MembersIPv4 != byLimit[0].MembersIPv4 {
		return errors.New("default selector members-ipv4 differed from | limit name")
	}
	return nil
}

// addressGroupURLSchemes proves AC-21 live transport behavior: fetches over plain
// http:// (with zero scheme warning) and verified https:// (trusted via
// SSL_CERT_FILE), then swaps the HTTPS server to an untrusted certificate and
// proves TLS verification fails without HTTP fallback while preserving the
// previous valid copy in nftables.
func addressGroupURLSchemes(ctx context.Context, args []string) error {
	sshPort, err := parseSSHPortArg(args, 0, "usage: plugin/address-group-url-schemes <ssh-port>")
	if err != nil {
		return err
	}
	httpPub := newAddressGroupHTTPPublisher()
	defer httpPub.close()

	httpsPub, err := newAddressGroupHTTPSPublisher()
	if err != nil {
		return err
	}
	defer httpsPub.close()

	const (
		groupHTTP  = "plain-http"
		groupHTTPS = "verified-https"
	)

	httpPub.setResource(agPathList, addressGroupURLResource{
		name: agNameList,
		body: []byte(agPrefixV4A + "\n"),
		etag: `"http-v1"`,
	})
	httpsPub.setResource(agPathList, addressGroupURLResource{
		name: agNameList,
		body: []byte(agPrefixV4B + "\n"),
		etag: `"https-v1"`,
	})

	var cfg textbuf.Buffer
	cfg.Str(agBaseSystemAndSSH(sshPort, false))
	cfg.Str("policy {\n")
	cfg.Str("\taddress-group ").Str(groupHTTP).Str(" { url \"").Str(httpPub.url(agPathList)).Str("\"; source-address auto; }\n")
	cfg.Str("\taddress-group ").Str(groupHTTPS).Str(" { url \"").Str(httpsPub.url(agPathList)).Str("\"; source-address auto; }\n")
	cfg.Str("}\n")
	cfg.Str("firewall {\n")
	cfg.Str("\tbackend kernel;\n")
	cfg.Str("\ttable ").Str(agURLTableSchemes).Str(" {\n")
	cfg.Str("\t\tfamily inet;\n")
	cfg.Str("\t\tchain input {\n")
	cfg.Str("\t\t\ttype filter;\n\t\t\thook input;\n\t\t\tpriority 0;\n\t\t\tpolicy accept;\n")
	cfg.Str("\t\t\tterm drop-http { when { source-address @").Str(groupHTTP).Str("; } then { drop; } }\n")
	cfg.Str("\t\t\tterm drop-https { when { source-address @").Str(groupHTTPS).Str("; } then { drop; } }\n")
	cfg.Str("\t\t}\n")
	cfg.Str("\t}\n")
	cfg.Str("}\n")

	workDir, err := filepath.Abs("ag-url-schemes")
	if err != nil {
		return err
	}
	d, err := startAddressGroupURLDaemon(ctx, workDir, "schemes.conf", cfg.String(), sshPort, map[string]string{
		"SSL_CERT_FILE": httpsPub.caFile,
	})
	if err != nil {
		return err
	}
	defer d.stop()

	if !Poll(ctx, agURLPollAttempts, agURLPollDelay, func() bool {
		return addressGroupSetHolds(ctx, agURLTableSchemes, groupHTTP, agPrefixV4A) &&
			addressGroupSetHolds(ctx, agURLTableSchemes, groupHTTPS, agPrefixV4B)
	}) {
		return errors.New("initial HTTP and verified HTTPS fetches never reached nftables\nlog:\n" + d.logContents())
	}

	logBefore := strings.ToLower(d.logContents())
	if strings.Contains(logBefore, "insecure") {
		return errors.New("unexpected insecure warning logged for http:// URL:\n" + d.logContents())
	}
	if strings.Contains(logBefore, "plain http") {
		return errors.New("unexpected plain-HTTP warning logged for http:// URL:\n" + d.logContents())
	}

	untrustedCert, err := generateTestLeafCert(nil, nil, addrLoopback)
	if err != nil {
		return err
	}
	httpsPub.setCertificate(untrustedCert)
	httpsPub.setResource(agPathList, addressGroupURLResource{
		name: agNameList,
		body: []byte(agPrefixV4C + "\n"),
		etag: `"https-v2"`,
	})
	httpsPub.clearRequests()
	httpPub.clearRequests()

	tlsOut, tlsErr := d.cliOnce(ctx, agUpdateGroupCmd+groupHTTPS+addressGroupJSONPipe)
	if tlsErr == nil {
		return errors.New("HTTPS update against untrusted certificate unexpectedly succeeded: " + tlsOut)
	}
	if len(httpsPub.requestsFor(agPathList)) != 0 {
		return errors.New("HTTPS server handled an HTTP request despite untrusted certificate")
	}
	if len(httpPub.requestsFor(agPathList)) != 0 {
		return errors.New("unexpected HTTP fallback observed on TLS failure")
	}

	if !addressGroupSetHolds(ctx, agURLTableSchemes, groupHTTPS, agPrefixV4B) {
		return errors.New("previous verified-https prefix was lost after TLS failure")
	}
	rows, rawRows, err := d.showGroups(ctx, " "+groupHTTPS)
	if err != nil {
		return err
	}
	if len(rows) != 1 {
		return errors.New("expected 1 row for verified-https: " + rawRows)
	}
	if rows[0].LastOutcome != agOutcomeFailedTransport {
		return errors.New("expected verified-https last-outcome failed-transport, got " + rows[0].LastOutcome)
	}
	if rows[0].MembersIPv4 != 1 {
		var tb textbuf.Buffer
		tb.Str("expected verified-https to keep 1 member, got ").Int(int64(rows[0].MembersIPv4))
		return errors.New(tb.String())
	}

	var out textbuf.Buffer
	out.Str("OK: address-group-url-schemes verified HTTP, trusted HTTPS, and TLS failure preserving last good copy\n")
	return out.StdOut()
}

// addressGroupContainerDestinationView proves AC-28 across four live states:
// held-back (indeterminate), populated non-covering (blocked), updated covering
// (accepted), and cleared (indeterminate again).
func addressGroupContainerDestinationView(ctx context.Context, args []string) error {
	sshPort, err := parseSSHPortArg(args, 0, "usage: plugin/address-group-container-destination-view <ssh-port> <pub-port>")
	if err != nil {
		return err
	}
	pubPort, err := parseSSHPortArg(args, 1, "usage: plugin/address-group-container-destination-view <ssh-port> <pub-port>")
	if err != nil {
		return err
	}

	pub := newAddressGroupHTTPPublisher()
	defer pub.close()
	pub.setResource(agPathFeed, addressGroupURLResource{statusOverride: http.StatusServiceUnavailable})

	var cfg textbuf.Buffer
	cfg.Str(agBaseSystemAndSSH(sshPort, false))
	cfg.Str("policy {\n")
	cfg.Str("\taddress-group ").Str(agURLGroupFeed).Str(" { url \"").Str(pub.url(agPathFeed)).Str("\"; source-address auto; retry-interval 60; }\n")
	cfg.Str("}\n")
	cfg.Str("interface {\n\tbackend kernel;\n}\n")
	cfg.Str("firewall {\n")
	cfg.Str("\tbackend kernel;\n")
	cfg.Str("\ttable ").Str(agURLTableContainer).Str(" {\n")
	cfg.Str("\t\tfamily inet;\n")
	cfg.Str("\t\tchain forward {\n")
	cfg.Str("\t\t\ttype filter;\n\t\t\thook forward;\n\t\t\tpriority 0;\n\t\t\tpolicy drop;\n")
	cfg.Str("\t\t\tterm allow-feed {\n")
	cfg.Str("\t\t\t\twhen { destination-address @").Str(agURLGroupFeed).Str("; }\n")
	cfg.Str("\t\t\t\tthen { accept; }\n")
	cfg.Str("\t\t\t}\n")
	cfg.Str("\t\t}\n")
	cfg.Str("\t}\n")
	cfg.Str("}\n")
	cfg.Str("container {\n")
	cfg.Str("\tnetwork ").Str(agContainerNetName).Str(" {\n")
	cfg.Str("\t\tprefix 10.88.0.0/24;\n")
	cfg.Str("\t}\n")
	cfg.Str("\tinstance app {\n")
	cfg.Str("\t\timage docker.io/library/busybox:latest;\n")
	cfg.Str("\t\tnetwork ").Str(agContainerNetName).Str(" { }\n")
	cfg.Str("\t\tport web {\n")
	cfg.Str("\t\t\tpublic-port ").Str(pubPort).Str(";\n")
	cfg.Str("\t\t\tcontainer-port 7070;\n")
	cfg.Str("\t\t}\n")
	cfg.Str("\t}\n")
	cfg.Str("}\n")

	workDir, err := filepath.Abs("ag-container-dest-view")
	if err != nil {
		return err
	}
	storeDir := filepath.Join(workDir, "container-store")
	if err := os.MkdirAll(storeDir, 0o750); err != nil {
		return err
	}
	d, err := startAddressGroupURLDaemon(ctx, workDir, "container-view.conf", cfg.String(), sshPort, map[string]string{
		"ze.test.container.store": storeDir,
	})
	if err != nil {
		return err
	}
	defer d.stop()

	// Phase 1: table held back -> indeterminate finding naming feed.
	if err := pollAppliedDestTable(ctx, d, func(_ agAppliedDestView, tbl agAppliedTable) bool {
		return tbl.HeldBack && slices.Contains(tbl.HeldGroups, agURLGroupFeed)
	}, "initial held-back applied-destinations"); err != nil {
		return err
	}
	if err := pollDoctorPortCodes(ctx, d, true, false, "phase 1 (held-back)"); err != nil {
		return err
	}

	// Phase 2: populate @feed with non-covering 10.99.0.0/24 -> blocked finding.
	pub.setResource(agPathFeed, addressGroupURLResource{
		name: agNameFeed,
		body: []byte("10.99.0.0/24\n"),
		etag: `"cv-v1"`,
	})
	if _, err := d.cli(ctx, agUpdateGroupCmd+agURLGroupFeed+addressGroupJSONPipe); err != nil {
		return err
	}

	var gen1 uint32
	if err := pollAppliedDestTable(ctx, d, func(view agAppliedDestView, tbl agAppliedTable) bool {
		if tbl.HeldBack {
			return false
		}
		if view.Generation == 0 {
			return false
		}
		if !appliedTableHasInterval(tbl, "10.99.0.0", "10.99.0.255") {
			return false
		}
		gen1 = view.Generation
		return true
	}, "phase 2 (10.99.0.0/24)"); err != nil {
		return err
	}
	if err := pollDoctorPortCodes(ctx, d, false, true, "phase 2 (blocked)"); err != nil {
		return err
	}

	// Phase 3: update @feed to covering 10.88.0.0/24 -> generation advances, both findings clear.
	pub.setResource(agPathFeed, addressGroupURLResource{
		name: agNameFeed,
		body: []byte("10.88.0.0/24\n"),
		etag: `"cv-v2"`,
	})
	if _, err := d.cli(ctx, agUpdateGroupCmd+agURLGroupFeed+addressGroupJSONPipe); err != nil {
		return err
	}

	if err := pollAppliedDestTable(ctx, d, func(view agAppliedDestView, tbl agAppliedTable) bool {
		if tbl.HeldBack {
			return false
		}
		if view.Generation <= gen1 {
			return false
		}
		return appliedTableHasInterval(tbl, "10.88.0.0", "10.88.0.255")
	}, "phase 3 (10.88.0.0/24)"); err != nil {
		return err
	}
	if err := pollDoctorPortCodes(ctx, d, false, false, "phase 3 (accepted)"); err != nil {
		return err
	}

	// Phase 4: clear @feed -> table held back again, indeterminate finding returns.
	if _, err := d.cli(ctx, agClearGroupCmd+agURLGroupFeed+addressGroupJSONPipe); err != nil {
		return err
	}
	if err := pollAppliedDestTable(ctx, d, func(_ agAppliedDestView, tbl agAppliedTable) bool {
		return tbl.HeldBack && slices.Contains(tbl.HeldGroups, agURLGroupFeed)
	}, "phase 4 (cleared held-back)"); err != nil {
		return err
	}
	if err := pollDoctorPortCodes(ctx, d, true, false, "phase 4 (cleared indeterminate)"); err != nil {
		return err
	}

	var out textbuf.Buffer
	out.Str("OK: address-group-container-destination-view verified held-back, blocked, accepted, and cleared states for ").
		Str(agContainerTargetAddr).Byte('\n')
	return out.StdOut()
}

func pollAppliedDestTable(
	ctx context.Context,
	d *addressGroupURLDaemon,
	check func(agAppliedDestView, agAppliedTable) bool,
	stage string,
) error {
	var lastRaw string
	if !Poll(ctx, agURLPollAttempts, agURLPollDelay, func() bool {
		raw, err := d.cliOnce(ctx, "show firewall applied-destinations"+addressGroupJSONPipe)
		// refuse-by-default: guards Poll -- an unreadable view cannot satisfy stage assertion.
		if err != nil {
			return false
		}
		lastRaw = raw
		var view agAppliedDestView
		// refuse-by-default: guards Poll -- malformed JSON cannot satisfy stage assertion.
		if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &view); err != nil {
			return false
		}
		for _, tbl := range view.Tables {
			if tbl.Table == agURLTableContainer {
				return check(view, tbl)
			}
		}
		return false
	}) {
		var tb textbuf.Buffer
		tb.Str(stage).Str(": applied-destinations never matched; last:\n").Str(lastRaw).
			Str("\ndaemon log:\n").Str(d.logContents())
		return errors.New(tb.String())
	}
	return nil
}

func appliedTableHasInterval(tbl agAppliedTable, lo, hi string) bool {
	for _, term := range tbl.Terms {
		for _, iv := range term.IntervalsV4 {
			if iv.Lo == lo && iv.Hi == hi {
				return true
			}
		}
	}
	return false
}

func pollDoctorPortCodes(ctx context.Context, d *addressGroupURLDaemon, wantIndet, wantBlocked bool, stage string) error {
	var lastRaw string
	if !Poll(ctx, agURLPollAttempts, agURLPollDelay, func() bool {
		raw, err := d.cliOnce(ctx, "show doctor"+addressGroupJSONPipe)
		// refuse-by-default: guards Poll -- failed show doctor cannot satisfy stage assertion.
		if err != nil {
			return false
		}
		lastRaw = raw
		hasIndet := strings.Contains(raw, agDoctorPortIndeterminate)
		hasBlocked := strings.Contains(raw, agDoctorPortBlocked)
		if hasIndet != wantIndet {
			return false
		}
		if hasBlocked != wantBlocked {
			return false
		}
		if wantIndet {
			return strings.Contains(raw, agUpdateGroupCmd+agURLGroupFeed)
		}
		return true
	}) {
		var tb textbuf.Buffer
		tb.Str(stage).Str(": show doctor findings did not match (wantIndet=").Bool(wantIndet).
			Str(" wantBlocked=").Bool(wantBlocked).Str(")\nlast:\n").Str(lastRaw)
		return errors.New(tb.String())
	}
	return nil
}
