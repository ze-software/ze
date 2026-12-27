// Design: docs/architecture/bgp/peeringdb-prefix-update.md -- PeeringDB prefix update command
// Overview: peer.go -- BGP peer lifecycle and introspection handlers

package peer

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/system"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/resolve/peeringdb"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var (
	errConfigPathNotSet = errors.New("config path not set")
	errNoPeersMatched   = errors.New("no peers matched")
)

const (
	peeringdbRateLimit = time.Second

	statusUpdated = "updated"
	statusSkipped = "skipped"
	statusError   = "error"
)

type prefixLookupClient interface {
	LookupASN(ctx context.Context, asn uint32) (peeringdb.PrefixCounts, error)
}

var newPrefixLookupClient = func(baseURL, sourceAddress string) (prefixLookupClient, error) {
	client, err := peeringdb.NewPeeringDB(baseURL)
	if err != nil {
		return nil, err
	}
	client.SetSourceAddress(sourceAddress)
	return client, nil
}

type peerResult struct {
	Peer    string         `json:"peer"`
	ASN     uint32         `json:"asn,omitempty"`
	Status  string         `json:"status"`
	Changes map[string]any `json:"changes,omitempty"`
	Error   string         `json:"error,omitempty"`
}

func handleBgpPeerPrefixUpdate(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	_, errResp, err := plugindispatch.RequireBGP(ctx, noBGPToLimit)
	if err != nil {
		return errResp, err
	}
	inst := effectiveInstance(ctx)

	configPath := ctx.Server.ConfigPath()
	if configPath == "" {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  "config path not available",
		}, errConfigPathNotSet
	}

	peers, errResp, err := filterPeersBySelectorValue(ctx, ctx.PeerSelector())
	if errResp != nil {
		return errResp, err
	}
	if len(peers) == 0 {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  "no peers found matching selector",
		}, errNoPeersMatched
	}

	ed, err := cli.NewEditorWithStorage(statestore.Store(), configPath)
	if err != nil {
		var tb textbuf.Buffer
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  tb.Str("cannot open config: ").Err(err).String(),
		}, fmt.Errorf("open config: %w", err)
	}
	defer func() { _ = ed.Close() }()

	session := cli.NewEditSession("peeringdb", "api")
	ed.SetSession(session)

	sc := system.ExtractSystemConfig(ed.Tree())

	if fault := validatePeeringDBConfigInInstance(sc.PeeringDBURL, sc.PeeringDBSourceAddress, inst); fault != nil {
		return plugin.OperatorErrorResponse(fault), fault
	}

	requestCtx := ctx.Context()
	client, err := newPrefixLookupClient(sc.PeeringDBURL, sc.PeeringDBSourceAddress)
	if err != nil {
		if fault, ok := errors.AsType[*opererr.Error](err); ok {
			return plugin.OperatorErrorResponse(fault), fault
		}
		return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, err
	}
	today := time.Now().Format(time.DateOnly)

	var results []peerResult
	var updated int

	for i := range peers {
		p := &peers[i]
		result := peerResult{Peer: p.Address.String()}

		peerAS, known := p.PeerAS.ASN()
		if !known {
			result.Status = statusSkipped
			result.Error = "remote AS not known: the peer has no configured AS and has not negotiated one yet"
			results = append(results, result)
			continue
		}
		result.ASN = peerAS

		counts, lookupErr := lookupPrefixCounts(requestCtx, client, peerAS, i > 0)
		if errors.Is(lookupErr, context.Canceled) || errors.Is(lookupErr, context.DeadlineExceeded) {
			return &plugin.Response{
				Status: plugin.StatusError,
				Error:  lookupErr.Error(),
			}, lookupErr
		}
		if lookupErr != nil {
			result.Status = statusError
			result.Error = lookupErr.Error()
			results = append(results, result)
			continue
		}

		if counts.Suspicious() {
			result.Status = statusSkipped
			result.Error = "PeeringDB returned zero prefixes (suspicious)"
			results = append(results, result)
			continue
		}

		if ok := updatePeerPrefixConfig(ed, inst, p, counts, sc.PeeringDBMargin, today, &result); !ok {
			results = append(results, result)
			continue
		}

		result.Status = statusUpdated
		results = append(results, result)
		updated++
	}

	if updated > 0 {
		if err := ed.SaveDraft(); err != nil {
			var tb textbuf.Buffer
			return &plugin.Response{
				Status: plugin.StatusError,
				Error:  tb.Str("failed to save draft: ").Err(err).String(),
			}, fmt.Errorf("save draft: %w", err)
		}
	}

	var b textbuf.Buffer
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			"results":    results,
			"updated":    updated,
			"total":      len(peers),
			fieldMessage: b.Str("updated ").Int(int64(updated)).Str(" of ").Int(int64(len(peers))).Str(" peer(s) -- run 'config commit' to apply").String(),
		},
	}, nil
}

func lookupPrefixCounts(ctx context.Context, client prefixLookupClient, asn uint32, waitBefore bool) (peeringdb.PrefixCounts, error) {
	if waitBefore {
		if err := waitForPeeringDBRateLimit(ctx, peeringdbRateLimit); err != nil {
			return peeringdb.PrefixCounts{}, err
		}
	}
	return client.LookupASN(ctx, asn)
}

func waitForPeeringDBRateLimit(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func updatePeerPrefixConfig(ed *cli.Editor, instance string, p *plugin.PeerInfo, counts peeringdb.PrefixCounts, margin uint8, today string, result *peerResult) bool {
	changes := make(map[string]any)
	peerKey := p.Name
	if peerKey == "" {
		peerKey = p.Address.String()
	}

	basePath := bgpConfigPath(instance, configListPeer, peerKey)

	if counts.IPv4 > 0 {
		newMax := peeringdb.ApplyMargin(counts.IPv4, margin)
		familyPath := append(basePath, "session", "family", "ipv4/unicast", "prefix") //nolint:gocritic // append to copy is intentional
		if setErr := ed.SetValue(familyPath, "maximum", textbuf.StringUint32(newMax)); setErr != nil {
			var tb textbuf.Buffer
			result.Status = statusError
			result.Error = tb.Str("set ipv4 maximum: ").Err(setErr).String()
			return false
		}
		if setErr := ed.SetValue(familyPath, "updated", today); setErr != nil {
			var tb textbuf.Buffer
			result.Status = statusError
			result.Error = tb.Str("set ipv4 updated timestamp: ").Err(setErr).String()
			return false
		}
		changes["ipv4/unicast"] = newMax
	}

	if counts.IPv6 > 0 {
		newMax := peeringdb.ApplyMargin(counts.IPv6, margin)
		familyPath := append(basePath, "session", "family", "ipv6/unicast", "prefix") //nolint:gocritic // append to copy is intentional
		if setErr := ed.SetValue(familyPath, "maximum", textbuf.StringUint32(newMax)); setErr != nil {
			var tb textbuf.Buffer
			result.Status = statusError
			result.Error = tb.Str("set ipv6 maximum: ").Err(setErr).String()
			return false
		}
		if setErr := ed.SetValue(familyPath, "updated", today); setErr != nil {
			var tb textbuf.Buffer
			result.Status = statusError
			result.Error = tb.Str("set ipv6 updated timestamp: ").Err(setErr).String()
			return false
		}
		changes["ipv6/unicast"] = newMax
	}

	result.Changes = changes
	return true
}

func validatePeeringDBConfig(rawURL, rawSource string) *opererr.Error {
	return validatePeeringDBConfigInInstance(rawURL, rawSource, "")
}

func validatePeeringDBConfigInInstance(rawURL, rawSource, instance string) *opererr.Error {
	const (
		fixURL    = "set system peeringdb url " + peeringdb.KnownURL
		fixSource = "set system peeringdb source-address auto"
	)
	cmdPrefix := instanceCommand("update bgp peer prefix", instance) + ": "
	trimmedURL := strings.TrimSpace(rawURL)
	trimmedSource := strings.TrimSpace(rawSource)
	if trimmedURL == "" && trimmedSource == "" {
		return opererr.New(
			cmdPrefix+"system peeringdb url and source-address are not set",
			"Ze contacts no PeeringDB server that the configuration does not name; prefix limits did not change",
			fixURL+"\n     "+fixSource,
		)
	}
	if trimmedURL == "" {
		return opererr.New(
			cmdPrefix+"system peeringdb url is not set",
			"Ze contacts no PeeringDB server that the configuration does not name; prefix limits did not change",
			fixURL,
		)
	}
	parsed, err := url.Parse(trimmedURL)
	if err != nil {
		return opererr.Wrap(err,
			cmdPrefix+"system peeringdb url "+trimmedURL+" is not valid",
			"Ze sends PeeringDB requests to an http or https URL; prefix limits did not change",
			fixURL,
		)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return opererr.New(
			cmdPrefix+"system peeringdb url "+trimmedURL+" must be an http or https URL",
			"Ze sends PeeringDB requests over HTTP or HTTPS; prefix limits did not change",
			fixURL,
		)
	}
	if parsed.Host == "" {
		return opererr.New(
			cmdPrefix+"system peeringdb url "+trimmedURL+" has no host",
			"Ze sends PeeringDB requests to an http or https URL with a host; prefix limits did not change",
			fixURL,
		)
	}
	if trimmedSource == "" {
		return opererr.New(
			cmdPrefix+"system peeringdb source-address is not set",
			"Ze opens this connection, so the configuration states the address it sends from; prefix limits did not change",
			fixSource,
		)
	}
	src, err := network.ParseSourceAddress(trimmedSource)
	if err != nil {
		return opererr.Wrap(err,
			cmdPrefix+"system peeringdb source-address "+trimmedSource+" cannot be used",
			"Ze opens this connection, so the configuration states an IP address of this router or auto; prefix limits did not change",
			fixSource,
		)
	}
	if src.IsListener() {
		return opererr.New(
			cmdPrefix+"system peeringdb source-address "+trimmedSource+" is an unspecified address",
			"Ze opens this connection, so the configuration states an IP address of this router or auto; prefix limits did not change",
			fixSource,
		)
	}
	if err := network.CheckSourceFamily(src, parsed.Hostname()); err != nil {
		return opererr.Wrap(err,
			cmdPrefix+err.Error(),
			"source-address and PeeringDB server must use the same IP address family; prefix limits did not change",
			fixSource,
		)
	}
	return nil
}
