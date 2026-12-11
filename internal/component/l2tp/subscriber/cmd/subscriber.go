// Design: docs/architecture/l2tp/subscriber-session-model.md -- subscriber CLI handlers

package cmd

import (
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	_ "github.com/ze-software/ze/internal/component/l2tp/subscriber/cmd/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/show"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	pipeOpLimit     = "limit"
	pipeOpExtensive = "extensive"
	limitKeyID      = "id"

	cmdShowSubscriber      = "show subscriber"
	enrichSubscriberDetail = "show subscriber detail"
	fixShowSubscriber      = "show subscriber | limit id <id> | extensive"

	// fieldAccessType and fieldState are session keys the column order and both
	// session maps share.
	fieldAccessType = "access-type"
	fieldState      = "state"

	// heldIDsShownMax bounds the subscriber IDs an unknown-ID refusal names.
	heldIDsShownMax = 10
)

func init() {
	registerSubscriberSelector()
	command.RegisterShape([]string{cmdShowSubscriber}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowSubscriber}, command.ColumnOrder{
		"id", "username", fieldAccessType, fieldState, "interface", "ipv4", "duration",
	})
	command.RegisterAddressFields(
		[]string{cmdShowSubscriber},
		"ipv4", "ipv6-prefix", "peer-addr", "dns-primary", "dns-secondary",
	)
	command.RegisterPipeFilters(
		[]string{cmdShowSubscriber},
		command.PipeFilter{
			Name:        pipeOpLimit,
			Description: "Narrow subscriber sessions by subscriber ID",
			Argument:    command.ArgText,
			Keys:        []string{limitKeyID},
			// A subscriber ID is text the access protocol issues
			// (`l2tp-<32 hex>` for L2TP), so it is judged as a name and the
			// handler refuses an ID the registry does not hold.
			KeyKinds: map[string]string{limitKeyID: command.ValueKindName},
		},
		command.PipeFilter{
			Name:        pipeOpExtensive,
			Description: "Show full detail for subscriber sessions",
			Argument:    command.ArgNone,
		},
	)
	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{WireMethod: "ze-l2tp:subscriber-summary", Handler: handleSummary},
	)
}

// registerSubscriberSelector declares what the dispatcher judges before
// handleSummary runs: one word after `show subscriber` is the value of
// `| limit id` (`show subscriber l2tp-...` runs as `| limit id l2tp-...`), and
// the retired `show subscriber id <id> detail` is refused naming its pipe form.
func registerSubscriberSelector() {
	command.RegisterDefaultSelector([]string{cmdShowSubscriber}, command.SelectByKey(limitKeyID))
	command.RegisterRetiredSpellings([]string{cmdShowSubscriber}, command.RetiredSpelling{
		Pattern:     "id <id> detail",
		Why:         "show subscriber narrows to one session with | limit id <id> and shows full detail with | extensive",
		Replacement: fixShowSubscriber,
	})
}

// handleSummary lists every subscriber session, or the one `| limit id`
// selects; `| extensive` answers full detail. Every word typed after the
// command reached the dispatcher first, so the handler reads only pipes.
func handleSummary(_ *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	svc := subscriber.LookupService()
	if svc == nil {
		return plugin.OperatorErrorResponse(opererr.New(
			"subscriber: registry not available",
			"the subscriber subsystem is not running in this daemon",
			"show status",
		)), nil
	}

	ops := validated.PipeOperations()
	extensive := command.HasPipeOperation(ops, pipeOpExtensive)
	ids := command.PipeKeyValues(ops, pipeOpLimit, limitKeyID)
	if len(ids) > 1 {
		return plugin.OperatorErrorResponse(opererr.New(
			"subscriber: multiple session IDs supplied",
			"show subscriber | limit id narrows to one subscriber session at a time",
			"show subscriber | limit id <id>",
		)), nil
	}
	if len(ids) == 1 {
		return subscriberByID(svc, ids[0], extensive)
	}

	counts := svc.Registry.Count()
	sessions := svc.Registry.All()

	out := make([]map[string]any, 0, len(sessions))
	for i := range sessions {
		out = append(out, renderSubscriber(&sessions[i], extensive))
	}

	payload := map[string]any{
		"total":    counts.Total,
		"pppoe":    counts.PPPoE,
		"l2tp":     counts.L2TP,
		"sessions": out,
	}
	return jsonResponse("subscriber summary", payload)
}

// subscriberByID answers the session id names, or refuses an ID the registry
// does not hold, naming the IDs it holds, so an unknown ID never answers no
// rows.
func subscriberByID(svc *subscriber.Service, id string, extensive bool) (*plugin.Response, error) {
	sess, ok := svc.Registry.Get(id)
	if !ok {
		var tb textbuf.Buffer
		return plugin.OperatorErrorResponse(opererr.New(
			tb.Str("subscriber: session ").Quoted(id).Str(" not found").String(),
			heldIDsWhy(svc.Registry.All()),
			cmdShowSubscriber,
		)), nil
	}
	return jsonResponse("subscriber detail", renderSubscriber(&sess, extensive))
}

// heldIDsWhy words the why of an unknown-ID refusal: the IDs of sessions,
// sorted, at most heldIDsShownMax of them, and how many more there are. The
// walk is bounded by the sessions the registry holds.
func heldIDsWhy(sessions []subscriber.Session) string {
	ids := make([]string, 0, len(sessions))
	for i := range sessions {
		ids = append(ids, sessions[i].ID)
	}
	if len(ids) == 0 {
		return "no subscriber session is active now"
	}
	slices.Sort(ids)
	shown := ids[:min(len(ids), heldIDsShownMax)]
	var why textbuf.Buffer
	why.Str("the active subscriber sessions are ").Str(textbuf.Join(shown, ", "))
	if hidden := len(ids) - len(shown); hidden > 0 {
		why.Str(", and ").Int(int64(hidden)).Str(" more")
	}
	return why.String()
}

func renderSubscriber(s *subscriber.Session, extensive bool) map[string]any {
	if extensive {
		detail := sessionFull(s)
		show.Enrich(enrichSubscriberDetail, detail)
		return detail
	}
	brief := sessionBrief(s)
	show.EnrichBrief(cmdShowSubscriber, brief)
	return brief
}

func sessionBrief(s *subscriber.Session) map[string]any {
	m := map[string]any{
		"id":            s.ID,
		fieldAccessType: string(s.AccessType),
		fieldState:      string(s.State),
		"username":      s.Username,
		"interface":     s.PppInterface,
	}
	if s.IPv4Addr.IsValid() {
		m["ipv4"] = s.IPv4Addr.String()
	}
	if !s.ActivatedAt.IsZero() {
		m["duration"] = time.Since(s.ActivatedAt).Truncate(time.Second).String()
	}
	return m
}

func sessionFull(s *subscriber.Session) map[string]any {
	m := map[string]any{
		"id":            s.ID,
		fieldAccessType: string(s.AccessType),
		fieldState:      string(s.State),
	}
	if s.Username != "" {
		m["username"] = s.Username
	}
	if s.AccessInterface != "" {
		m["access-interface"] = s.AccessInterface
	}
	if s.PppInterface != "" {
		m["ppp-interface"] = s.PppInterface
	}
	if s.NegotiatedMRU != 0 {
		m["negotiated-mru"] = s.NegotiatedMRU
	}
	if s.AuthMethod != "" {
		m["auth-method"] = s.AuthMethod
	}
	if s.PoolName != "" {
		m["pool"] = s.PoolName
	}
	if s.ServiceGroup != "" {
		m["service-group"] = s.ServiceGroup
	}
	if s.DownloadRate != 0 {
		m["download-rate"] = s.DownloadRate
	}
	if s.UploadRate != 0 {
		m["upload-rate"] = s.UploadRate
	}
	if s.AcctSessionID != "" {
		m["acct-session-id"] = s.AcctSessionID
	}
	if len(s.MAC) > 0 {
		m["mac"] = s.MAC.String()
	}
	if s.IPv4Addr.IsValid() {
		m["ipv4"] = s.IPv4Addr.String()
	}
	if s.DNSPrimary.IsValid() {
		m["dns-primary"] = s.DNSPrimary.String()
	}
	if s.DNSSecondary.IsValid() {
		m["dns-secondary"] = s.DNSSecondary.String()
	}
	// The IPv6CP interface identifier (RFC 5072 Section 4.1) is raw hex:
	// uppercase, no 0x. A zero identifier is no IPv6 family, so the key is
	// omitted, as ipv4 is while no IPv4 address is held.
	if s.IPv6InterfaceID != [8]byte{} {
		m["ipv6-interface-id"] = strings.ToUpper(hex.EncodeToString(s.IPv6InterfaceID[:]))
	}
	if s.IPv6Prefix.IsValid() {
		m["ipv6-prefix"] = s.IPv6Prefix.String()
	}
	if !s.ActivatedAt.IsZero() {
		m["activated-at"] = s.ActivatedAt.UTC().Format("2006-01-02T15:04:05Z07:00")
		m["duration"] = time.Since(s.ActivatedAt).Truncate(time.Second).String()
	}
	if s.PPPoESID != 0 {
		m["pppoe-sid"] = s.PPPoESID
	}
	if s.ServiceName != "" {
		m["service-name"] = s.ServiceName
	}
	if s.TunnelID != 0 || s.SessionID != 0 {
		m["tunnel-id"] = s.TunnelID
		m["session-id"] = s.SessionID
	}
	if s.PeerAddr.IsValid() {
		m["peer-addr"] = s.PeerAddr.String()
	}
	return m
}

func jsonResponse(_ string, payload any) (*plugin.Response, error) {
	if m, ok := payload.(map[string]any); ok {
		return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map(m)}, nil
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.RawJSON(data)}, nil
}
