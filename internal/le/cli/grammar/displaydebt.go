// Design: docs/architecture/cli/root-namespace-grammar.md -- Gates 1-3 (M1/M2, P1/P2, N1/N2) and debt ledgers
// Related: cligrammar.go -- calls checkDisplayPipeGates during Check
// Related: flagdebt.go -- Feeder 7 debt-ledger pattern mirrored here

package cligrammar

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/grammar"
	pluginregistry "github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// displayDebtKey uniquely identifies one tracked violation in Gates 1-3 so a
// debt-listed command that introduces a NEW violation on another rule or item
// still fails the gate.
type displayDebtKey struct {
	Rule    string
	Command string
	Item    string
}

// formatDisplayDebtKey renders a debt key in the single-line form printed in
// reports ("<rule> <command> (<item>)").
func formatDisplayDebtKey(key displayDebtKey) string {
	var tb textbuf.Buffer
	tb.Str(key.Rule).Byte(' ').Str(key.Command)
	if key.Item != "" {
		tb.Str(" (").Str(key.Item).Byte(')')
	}
	return tb.String()
}

// Shared command and item names referenced by both positions.go and the display
// debt ledgers.
const (
	cmdShowCapture = "show capture"
	cmdShowRoute   = "show route"
	itemCount      = "count"
	itemPeer       = "peer"
	itemLimit      = "limit"
	itemPrefix     = "prefix"
)

// Standing reasons for Stage 3 debt burn-down across Gates 1-3.
const (
	debtReasonMissingShape   = "pre-existing display command without declared answer-shape; declare command.RegisterShape / CommandDecl.Shape in Stage 3"
	debtReasonMissingColumns = "pre-existing tab/map display command without declared column-orders; declare command.RegisterColumns / CommandDecl.Columns in Stage 3"
	debtReasonPathViewWord   = "pre-existing display command with view/modifier segment in path; move to pipe operator in Stage 3"
	debtReasonPathFilterArg  = "pre-existing display command with filter/selector/paging leaf in path; move to `| limit <key> <value>` or row operators in Stage 3"
	debtReasonAdHocPipe      = "pre-existing ad-hoc ArgText or retired view pipe; migrate to `| limit <key> <value>` or standard view vocabulary in Stage 3"
	debtReasonAliasField     = "pre-existing pipe alias field absent from declared column-orders; align column orders or alias expansion in Stage 3"
)

// displayMetadataDebt is this checkout's tracked Gate 1 debt (M1 missing
// answer-shape, M2 missing column-orders for tab/map). Every entry is counted
// and printed; an unlisted violation fails the gate, and a resolved entry
// prints `FIXED, delete this entry` without reddening concurrent sessions.
//
//nolint:goconst // a ledger of command paths and rule keys: extracting constants hides which command each entry tracks.
var displayMetadataDebt = map[displayDebtKey]string{
	// M1: piped monitor commands lacking declared answer-shape.
	{grammar.RuleMissingAnswerShape, "monitor bgp", "answer-shape"}:            debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "monitor event", "answer-shape"}:          debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "monitor interface rate", "answer-shape"}: debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "monitor system netlink", "answer-shape"}: debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "monitor traffic stat", "answer-shape"}:   debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "monitor vpn ipsec", "answer-shape"}:      debtReasonMissingShape,

	// M1: piped show commands lacking declared answer-shape.
	{grammar.RuleMissingAnswerShape, "show aaa accounting", "answer-shape"}:                   debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show agent context", "answer-shape"}:                    debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show agent skill", "answer-shape"}:                      debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show announcements", "answer-shape"}:                    debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show anomaly detect", "answer-shape"}:                   debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show anomaly observe", "answer-shape"}:                  debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show anomaly shape", "answer-shape"}:                    debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show arp", "answer-shape"}:                              debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show as112", "answer-shape"}:                            debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show audit", "answer-shape"}:                            debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show bfd profile", "answer-shape"}:                      debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show bfd session address", "answer-shape"}:              debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show bfd sessions", "answer-shape"}:                     debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show bgp decode", "answer-shape"}:                       debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show bgp encode", "answer-shape"}:                       debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show bmp collectors", "answer-shape"}:                   debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show bmp peers", "answer-shape"}:                        debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show bmp rib", "answer-shape"}:                          debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show bmp sessions", "answer-shape"}:                     debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show cache", "answer-shape"}:                            debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, cmdShowCapture, "answer-shape"}:                          debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show capture interface", "answer-shape"}:                debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show capture raw", "answer-shape"}:                      debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show class-of-service", "answer-shape"}:                 debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show command complete", "answer-shape"}:                 debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show command list", "answer-shape"}:                     debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show config running", "answer-shape"}:                   debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show crashes", "answer-shape"}:                          debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show ddos flowspec", "answer-shape"}:                    debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show ddos incidents", "answer-shape"}:                   debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show ddos local", "answer-shape"}:                       debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show ddos status", "answer-shape"}:                      debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show debug", "answer-shape"}:                            debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show debug profile", "answer-shape"}:                    debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show diagnostic", "answer-shape"}:                       debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show dns cache list", "answer-shape"}:                   debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show dns cache record", "answer-shape"}:                 debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show dns cache stats", "answer-shape"}:                  debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show dns lookup", "answer-shape"}:                       debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show dns resolver", "answer-shape"}:                     debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show doctor", "answer-shape"}:                           debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show ecmp-groups", "answer-shape"}:                      debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show errors", "answer-shape"}:                           debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show event delivery", "answer-shape"}:                   debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show event list", "answer-shape"}:                       debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show event namespaces", "answer-shape"}:                 debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show event recent", "answer-shape"}:                     debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show fib kernel", "answer-shape"}:                       debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show fib p4", "answer-shape"}:                           debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show fib vpp", "answer-shape"}:                          debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show firewall domain-group", "answer-shape"}:            debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show firewall group", "answer-shape"}:                   debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show firewall irr", "answer-shape"}:                     debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show firewall irr prefix", "answer-shape"}:              debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show firewall ruleset", "answer-shape"}:                 debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show firewall trace", "answer-shape"}:                   debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show flow export", "answer-shape"}:                      debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show flow recent", "answer-shape"}:                      debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show geodns", "answer-shape"}:                           debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show gnmi", "answer-shape"}:                             debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show health", "answer-shape"}:                           debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show host", "answer-shape"}:                             debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show host all", "answer-shape"}:                         debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show host cpu", "answer-shape"}:                         debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show host dmi", "answer-shape"}:                         debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show host kernel", "answer-shape"}:                      debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show host memory", "answer-shape"}:                      debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show host nic", "answer-shape"}:                         debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show host platform", "answer-shape"}:                    debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show host storage", "answer-shape"}:                     debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show host thermal", "answer-shape"}:                     debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show host trend", "answer-shape"}:                       debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show interface", "answer-shape"}:                        debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show interface brief", "answer-shape"}:                  debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show interface counters", "answer-shape"}:               debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show interface delegated-prefix", "answer-shape"}:       debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show interface errors", "answer-shape"}:                 debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show interface pppoe-client", "answer-shape"}:           debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show interface rate", "answer-shape"}:                   debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show interface scan", "answer-shape"}:                   debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show isis database", "answer-shape"}:                    debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show isis database detail", "answer-shape"}:             debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show isis hostname", "answer-shape"}:                    debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show isis interface", "answer-shape"}:                   debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show isis neighbor", "answer-shape"}:                    debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show isis route", "answer-shape"}:                       debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show isis route ipv6", "answer-shape"}:                  debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show isis spf-log", "answer-shape"}:                     debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show l2tp", "answer-shape"}:                             debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show l2tp config", "answer-shape"}:                      debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show l2tp cqm", "answer-shape"}:                         debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show l2tp echo", "answer-shape"}:                        debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show l2tp health", "answer-shape"}:                      debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show l2tp listeners", "answer-shape"}:                   debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show l2tp observer", "answer-shape"}:                    debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show l2tp observer all", "answer-shape"}:                debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show l2tp pool", "answer-shape"}:                        debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show l2tp reliable", "answer-shape"}:                    debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show l2tp session", "answer-shape"}:                     debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show l2tp session history", "answer-shape"}:             debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show l2tp session traffic", "answer-shape"}:             debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show l2tp sessions", "answer-shape"}:                    debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show l2tp shaper", "answer-shape"}:                      debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show l2tp statistics", "answer-shape"}:                  debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show l2tp tunnel", "answer-shape"}:                      debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show l2tp tunnel history", "answer-shape"}:              debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show l2tp tunnels", "answer-shape"}:                     debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show ldp binding", "answer-shape"}:                      debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show ldp neighbor", "answer-shape"}:                     debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show log levels", "answer-shape"}:                       debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show log recent", "answer-shape"}:                       debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show metrics", "answer-shape"}:                          debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show metrics list", "answer-shape"}:                     debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show metrics pool", "answer-shape"}:                     debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show metrics values", "answer-shape"}:                   debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show mpls forwarding", "answer-shape"}:                  debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show neighbor", "answer-shape"}:                         debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show nexthop-table", "answer-shape"}:                    debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show ospf", "answer-shape"}:                             debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show ospf border-routers", "answer-shape"}:              debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show ospf database", "answer-shape"}:                    debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show ospf database asbr-summary", "answer-shape"}:       debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show ospf database external", "answer-shape"}:           debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show ospf database network", "answer-shape"}:            debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show ospf database nssa-external", "answer-shape"}:      debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show ospf database opaque-area", "answer-shape"}:        debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show ospf database opaque-area detail", "answer-shape"}: debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show ospf database opaque-as", "answer-shape"}:          debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show ospf database opaque-as detail", "answer-shape"}:   debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show ospf database opaque-link", "answer-shape"}:        debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show ospf database opaque-link detail", "answer-shape"}: debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show ospf database router", "answer-shape"}:             debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show ospf database summary", "answer-shape"}:            debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show ospf graceful-restart", "answer-shape"}:            debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show ospf instance", "answer-shape"}:                    debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show ospf interface", "answer-shape"}:                   debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show ospf interface detail", "answer-shape"}:            debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show ospf ipv6", "answer-shape"}:                        debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show ospf ipv6 instance", "answer-shape"}:               debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show ospf ldp-sync", "answer-shape"}:                    debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show ospf neighbor", "answer-shape"}:                    debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show ospf neighbor detail", "answer-shape"}:             debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show ospf route", "answer-shape"}:                       debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show ospf route fast-reroute", "answer-shape"}:          debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show ospf segment-routing", "answer-shape"}:             debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show ospf spf", "answer-shape"}:                         debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show ospf spf detail", "answer-shape"}:                  debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show ospf te-database", "answer-shape"}:                 debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show ospf virtual-links", "answer-shape"}:               debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show ping", "answer-shape"}:                             debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show pki certificate", "answer-shape"}:                  debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show pki certificate bundle pem", "answer-shape"}:       debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show pki certificate fingerprint", "answer-shape"}:      debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show pki certificate pem", "answer-shape"}:              debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show pki certificates", "answer-shape"}:                 debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show pki local-ca pem", "answer-shape"}:                 debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show policy chain", "answer-shape"}:                     debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show policy list", "answer-shape"}:                      debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show policy routes", "answer-shape"}:                    debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show policy test", "answer-shape"}:                      debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show pppoe", "answer-shape"}:                            debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show pppoe interfaces", "answer-shape"}:                 debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show pppoe session", "answer-shape"}:                    debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show pppoe sessions", "answer-shape"}:                   debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show pppoe statistics", "answer-shape"}:                 debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show probe-round", "answer-shape"}:                      debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show resolve rir", "answer-shape"}:                      debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show rib", "answer-shape"}:                              debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show rib candidates", "answer-shape"}:                   debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, cmdShowRoute, "answer-shape"}:                            debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show route lookup", "answer-shape"}:                     debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show rr peers", "answer-shape"}:                         debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show rr status", "answer-shape"}:                        debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show rsvp-te fast-reroute", "answer-shape"}:             debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show rsvp-te interface", "answer-shape"}:                debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show rsvp-te lsp", "answer-shape"}:                      debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show rsvp-te session", "answer-shape"}:                  debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show rsvp-te tunnel", "answer-shape"}:                   debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show runtime memory", "answer-shape"}:                   debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show skill", "answer-shape"}:                            debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show skills", "answer-shape"}:                           debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show static", "answer-shape"}:                           debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show storage smart", "answer-shape"}:                    debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show subscriber", "answer-shape"}:                       debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show sysctl", "answer-shape"}:                           debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show sysctl key", "answer-shape"}:                       debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show sysctl keys", "answer-shape"}:                      debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show sysctl profile", "answer-shape"}:                   debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show sysctl profiles", "answer-shape"}:                  debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show system bad-packets", "answer-shape"}:               debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show system conntrack", "answer-shape"}:                 debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show system cpu", "answer-shape"}:                       debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show system date", "answer-shape"}:                      debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show system dns", "answer-shape"}:                       debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show system drift", "answer-shape"}:                     debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show system file-descriptors", "answer-shape"}:          debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show system goroutines", "answer-shape"}:                debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show system kernel-log", "answer-shape"}:                debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show system memory", "answer-shape"}:                    debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show system platform", "answer-shape"}:                  debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show system profile", "answer-shape"}:                   debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show system reload history", "answer-shape"}:            debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show system reload status", "answer-shape"}:             debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show system sockets", "answer-shape"}:                   debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show system subsystem list", "answer-shape"}:            debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show system trace", "answer-shape"}:                     debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show system triage", "answer-shape"}:                    debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show system update", "answer-shape"}:                    debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show system update history", "answer-shape"}:            debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show system watchdog", "answer-shape"}:                  debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show tcp-check", "answer-shape"}:                        debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show traceroute", "answer-shape"}:                       debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show traffic control", "answer-shape"}:                  debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show traffic feature", "answer-shape"}:                  debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show traffic stat", "answer-shape"}:                     debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show traffic usage", "answer-shape"}:                    debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show uptime", "answer-shape"}:                           debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show version", "answer-shape"}:                          debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show vpn ipsec dataplane drift", "answer-shape"}:        debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show vpn ipsec dataplane policy", "answer-shape"}:       debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show vpn ipsec dataplane sa", "answer-shape"}:           debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show vpn ipsec peer", "answer-shape"}:                   debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show vpn ipsec sa", "answer-shape"}:                     debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show vpn ipsec status", "answer-shape"}:                 debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show vpp runtime", "answer-shape"}:                      debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show vpp trace clear", "answer-shape"}:                  debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show vpp trace show", "answer-shape"}:                   debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show vpp trace start", "answer-shape"}:                  debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show vrrp", "answer-shape"}:                             debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show vrrp interface", "answer-shape"}:                   debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show vrrp statistics", "answer-shape"}:                  debtReasonMissingShape,
	{grammar.RuleMissingAnswerShape, "show warnings", "answer-shape"}:                         debtReasonMissingShape,

	// M2: piped tab/map display commands lacking declared column-orders.
	{grammar.RuleMissingColumnOrders, "monitor ping", "column-orders"}:                     debtReasonMissingColumns,
	{grammar.RuleMissingColumnOrders, "monitor traceroute", "column-orders"}:               debtReasonMissingColumns,
	{grammar.RuleMissingColumnOrders, "show bgp adj-rib-in", "column-orders"}:              debtReasonMissingColumns,
	{grammar.RuleMissingColumnOrders, "show bgp healthcheck", "column-orders"}:             debtReasonMissingColumns,
	{grammar.RuleMissingColumnOrders, "show bgp rib events", "column-orders"}:              debtReasonMissingColumns,
	{grammar.RuleMissingColumnOrders, "show bgp rib help", "column-orders"}:                debtReasonMissingColumns,
	{grammar.RuleMissingColumnOrders, "show command catalog", "column-orders"}:             debtReasonMissingColumns,
	{grammar.RuleMissingColumnOrders, "show config artifact config list", "column-orders"}: debtReasonMissingColumns,
	{grammar.RuleMissingColumnOrders, "show config artifact key list", "column-orders"}:    debtReasonMissingColumns,
	{grammar.RuleMissingColumnOrders, "show config artifact list", "column-orders"}:        debtReasonMissingColumns,
	{grammar.RuleMissingColumnOrders, "show yang completion", "column-orders"}:             debtReasonMissingColumns,
}

// displayPathDebt is this checkout's tracked Gate 2 debt (P1 path-baked view
// words at token index >= 2, P2 path-baked filter/selector/paging leaves).
//
//nolint:goconst // a ledger of command paths and offending segments/leaves.
var displayPathDebt = map[displayDebtKey]string{
	// P1: path-baked view/modifier words at token index >= 2.
	{grammar.RuleDisplayPathViewWord, "show bgp adj-rib-in status", "status"}:            debtReasonPathViewWord,
	{grammar.RuleDisplayPathViewWord, "show bgp rib best status", "status"}:              debtReasonPathViewWord,
	{grammar.RuleDisplayPathViewWord, "show bgp rib status", "status"}:                   debtReasonPathViewWord,
	{grammar.RuleDisplayPathViewWord, "show bgp rpki status", "status"}:                  debtReasonPathViewWord,
	{grammar.RuleDisplayPathViewWord, "show bgp rpki summary", "summary"}:                debtReasonPathViewWord,
	{grammar.RuleDisplayPathViewWord, "show bgp rs status", "status"}:                    debtReasonPathViewWord,
	{grammar.RuleDisplayPathViewWord, "show ddos status", "status"}:                      debtReasonPathViewWord,
	{grammar.RuleDisplayPathViewWord, "show dns cache stats", "stats"}:                   debtReasonPathViewWord,
	{grammar.RuleDisplayPathViewWord, "show fib dummy counters", "counters"}:             debtReasonPathViewWord,
	{grammar.RuleDisplayPathViewWord, "show fleet status", "status"}:                     debtReasonPathViewWord,
	{grammar.RuleDisplayPathViewWord, "show host all", "all"}:                            debtReasonPathViewWord,
	{grammar.RuleDisplayPathViewWord, "show interface brief", "brief"}:                   debtReasonPathViewWord,
	{grammar.RuleDisplayPathViewWord, "show interface counters", "counters"}:             debtReasonPathViewWord,
	{grammar.RuleDisplayPathViewWord, "show interface errors", "errors"}:                 debtReasonPathViewWord,
	{grammar.RuleDisplayPathViewWord, "show isis database detail", "detail"}:             debtReasonPathViewWord,
	{grammar.RuleDisplayPathViewWord, "show l2tp observer all", "all"}:                   debtReasonPathViewWord,
	{grammar.RuleDisplayPathViewWord, "show l2tp statistics", "statistics"}:              debtReasonPathViewWord,
	{grammar.RuleDisplayPathViewWord, "show ospf database opaque-area detail", "detail"}: debtReasonPathViewWord,
	{grammar.RuleDisplayPathViewWord, "show ospf database opaque-as detail", "detail"}:   debtReasonPathViewWord,
	{grammar.RuleDisplayPathViewWord, "show ospf database opaque-link detail", "detail"}: debtReasonPathViewWord,
	{grammar.RuleDisplayPathViewWord, "show ospf database summary", "summary"}:           debtReasonPathViewWord,
	{grammar.RuleDisplayPathViewWord, "show ospf interface detail", "detail"}:            debtReasonPathViewWord,
	{grammar.RuleDisplayPathViewWord, "show ospf ipv6 database detail", "detail"}:        debtReasonPathViewWord,
	{grammar.RuleDisplayPathViewWord, "show ospf ipv6 database extended", "extended"}:    debtReasonPathViewWord,
	{grammar.RuleDisplayPathViewWord, "show ospf ipv6 database router detail", "detail"}: debtReasonPathViewWord,
	{grammar.RuleDisplayPathViewWord, "show ospf ipv6 database scope area", "scope"}:     debtReasonPathViewWord,
	{grammar.RuleDisplayPathViewWord, "show ospf ipv6 database scope as", "scope"}:       debtReasonPathViewWord,
	{grammar.RuleDisplayPathViewWord, "show ospf ipv6 database scope link", "scope"}:     debtReasonPathViewWord,
	{grammar.RuleDisplayPathViewWord, "show ospf ipv6 interface detail", "detail"}:       debtReasonPathViewWord,
	{grammar.RuleDisplayPathViewWord, "show ospf ipv6 neighbor detail", "detail"}:        debtReasonPathViewWord,
	{grammar.RuleDisplayPathViewWord, "show ospf ipv6 spf detail", "detail"}:             debtReasonPathViewWord,
	{grammar.RuleDisplayPathViewWord, "show ospf neighbor detail", "detail"}:             debtReasonPathViewWord,
	{grammar.RuleDisplayPathViewWord, "show ospf spf detail", "detail"}:                  debtReasonPathViewWord,
	{grammar.RuleDisplayPathViewWord, "show pppoe statistics", "statistics"}:             debtReasonPathViewWord,
	{grammar.RuleDisplayPathViewWord, "show rr status", "status"}:                        debtReasonPathViewWord,
	{grammar.RuleDisplayPathViewWord, "show system reload status", "status"}:             debtReasonPathViewWord,
	{grammar.RuleDisplayPathViewWord, "show vpn ipsec status", "status"}:                 debtReasonPathViewWord,
	{grammar.RuleDisplayPathViewWord, "show vrrp statistics", "statistics"}:              debtReasonPathViewWord,

	// P2: path-baked filter, selector, or paging leaves on non-computation display commands.
	{grammar.RuleDisplayPathFilterArg, "monitor traffic stat", "name"}:                                 debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show audit", itemCount}:                                        debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show bfd session address", "address"}:                          debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show bgp irr prefix", itemPeer}:                                debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, cmdShowCapture, itemCount}:                                      debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, cmdShowCapture, itemPeer}:                                       debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show capture interface", itemCount}:                            debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show capture raw", itemCount}:                                  debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show crashes", "name"}:                                         debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show debug profile", "name"}:                                   debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show firewall domain-group", "name"}:                           debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show flow export", "name"}:                                     debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show log recent", itemCount}:                                   debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show mpls forwarding", itemLimit}:                              debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show mtu", "view"}:                                             debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show ospf database router-information", "address-family"}:      debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show ospf ipv6 database", "address-family"}:                    debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show ospf ipv6 database detail", "address-family"}:             debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show ospf ipv6 database extended", "address-family"}:           debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show ospf ipv6 database router detail", "address-family"}:      debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show ospf ipv6 database router-information", "address-family"}: debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show ospf ipv6 database scope area", "address-family"}:         debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show ospf ipv6 database scope as", "address-family"}:           debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show ospf ipv6 database scope link", "address-family"}:         debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show ospf ipv6 database segment-routing", "address-family"}:    debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show ospf ipv6 graceful-restart", "address-family"}:            debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show ospf ipv6 interface", "address-family"}:                   debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show ospf ipv6 interface detail", "address-family"}:            debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show ospf ipv6 neighbor", "address-family"}:                    debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show ospf ipv6 neighbor detail", "address-family"}:             debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show ospf ipv6 route", "address-family"}:                       debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show ospf ipv6 segment-routing", "address-family"}:             debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show ospf ipv6 spf", "address-family"}:                         debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show ospf ipv6 spf detail", "address-family"}:                  debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show ping", itemCount}:                                         debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, cmdShowRoute, itemLimit}:                                        debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show skill", "full"}:                                           debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show system bad-packets", itemCount}:                           debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show system file-descriptors", "mode"}:                         debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show system goroutines", "mode"}:                               debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show system kernel-log", itemCount}:                            debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show system reload history", itemCount}:                        debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show system trace", "id"}:                                      debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show traffic feature", "name"}:                                 debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show traffic stat", "name"}:                                    debtReasonPathFilterArg,
	{grammar.RuleDisplayPathFilterArg, "show traffic usage", "name"}:                                   debtReasonPathFilterArg,
}

// pipeNamingDebt is this checkout's tracked Gate 3 debt (N1 ad-hoc ArgText
// pipes without Keys and retired view synonyms; N2 pipe alias projected fields
// missing from declared column-orders).
//
//nolint:goconst // a ledger of command paths and offending pipe/alias items.
var pipeNamingDebt = map[displayDebtKey]string{
	// N1: ad-hoc ArgText pipes without Keys and retired synonyms (Choice C-1(a)).
	{grammar.RulePipeAdHocName, "show audit", "operation"}:                  debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show bgp adj-rib-in pre-policy", "exact"}:  debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show bgp adj-rib-in pre-policy", "family"}: debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show bgp adj-rib-in pre-policy", itemPeer}: debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show bgp peer rib", "as-path-list"}:        debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show bgp peer rib", "aspath"}:              debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show bgp peer rib", "community"}:           debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show bgp peer rib", "community-list"}:      debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show bgp peer rib", "covering"}:            debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show bgp peer rib", "detail"}:              debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show bgp peer rib", "exact"}:               debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show bgp peer rib", "family"}:              debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show bgp peer rib", "path"}:                debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show bgp peer rib", itemPrefix}:            debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show bgp peer rib", "regexp"}:              debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show bgp rib", "as-path-list"}:             debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show bgp rib", "aspath"}:                   debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show bgp rib", "community"}:                debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show bgp rib", "community-list"}:           debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show bgp rib", "covering"}:                 debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show bgp rib", "detail"}:                   debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show bgp rib", "exact"}:                    debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show bgp rib", "family"}:                   debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show bgp rib", "path"}:                     debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show bgp rib", itemPrefix}:                 debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show bgp rib", "regexp"}:                   debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show bgp rib best", "aspath"}:              debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show bgp rib best", "community"}:           debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show bgp rib best", "family"}:              debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show bgp rib best", "path"}:                debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show bgp rib best", itemPrefix}:            debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show bgp rib best", "regexp"}:              debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show bgp rib protocol", "aspath"}:          debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show bgp rib protocol", "community"}:       debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show bgp rib protocol", "covering"}:        debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show bgp rib protocol", "exact"}:           debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show bgp rib protocol", "family"}:          debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show bgp rib protocol", "path"}:            debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show bgp rib protocol", itemPrefix}:        debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show bgp rib protocol", "regexp"}:          debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show errors", "operation"}:                 debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show event recent", "operation"}:           debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show fleet alarm", "cursor"}:               debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show fleet alarm", "device"}:               debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show fleet alarm", "hidden"}:               debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show fleet alarm", "kind"}:                 debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show fleet alarm", "severity"}:             debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show fleet alarm history", "cursor"}:       debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show fleet audit", "device"}:               debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show fleet audit", "since"}:                debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show fleet audit", "type"}:                 debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show fleet audit", "until"}:                debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show fleet devices", "label"}:              debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show fleet sample latest", "device"}:       debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show fleet sample latest", "figure"}:       debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show fleet sample latest", "label"}:        debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show fleet sample latest", "rank"}:         debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show fleet sample series", "device"}:       debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show fleet sample series", "figure"}:       debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show fleet sample series", "from"}:         debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show fleet sample series", "label"}:        debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show fleet sample series", "until"}:        debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show log recent", "operation"}:             debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show log recent", "plugin"}:                debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show runtime memory", "plugin"}:            debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show system bad-packets", "protocol"}:      debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show system drift", "subsystem"}:           debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show system goroutines", "plugin"}:         debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show system memory", "plugin"}:             debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show system profile", "plugin"}:            debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show system reload history", "operation"}:  debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "show thanks licence", "name"}:              debtReasonAdHocPipe,
	{grammar.RulePipeAdHocName, "thanks licence", "name"}:                   debtReasonAdHocPipe,

	// N2: pipe alias projected fields absent from single CommandDecl.Columns order.
	{grammar.RulePipeAliasField, "show bgp rpki", "summary:aspa-enabled"}:         debtReasonAliasField,
	{grammar.RulePipeAliasField, "show bgp rpki", "summary:aspa-records"}:         debtReasonAliasField,
	{grammar.RulePipeAliasField, "show bgp rpki", "summary:sessions-established"}: debtReasonAliasField,
	{grammar.RulePipeAliasField, "show bgp rpki", "summary:sessions-synced"}:      debtReasonAliasField,
	{grammar.RulePipeAliasField, "show bgp rpki", "summary:sessions-total"}:       debtReasonAliasField,
	{grammar.RulePipeAliasField, "show bgp rpki", "summary:validation-enabled"}:   debtReasonAliasField,
	{grammar.RulePipeAliasField, "show bgp rpki", "summary:vrp-count"}:            debtReasonAliasField,
}

// visibleCommand is one command collected from the YANG command tree, compiled-in
// plugin registrations, or local command registry for Gates 1-3.
type visibleCommand struct {
	path             string
	node             *command.Node
	pipeLayerReached bool
}

// checkDisplayPipeGates runs Gates 1-3 (M1/M2, P1/P2, N1/N2) over the live
// visible command surface, enforces non-zero population floors, and partitions
// findings against the three Feeder 7-style debt ledgers.
func checkDisplayPipeGates(commandTree *command.Node, tree string, result *Result) error {
	visible := collectVisibleCommands(commandTree)
	declarations := command.ReadDeclarations()

	var (
		metaEntries  []grammar.DisplayMetadataEntry
		pathEntries  []grammar.DisplayPathEntry
		pipeEntries  []grammar.PipeNamingEntry
		aliasEntries []grammar.PipeAliasEntry
	)

	for _, cmd := range visible {
		declared := declarations.ForCommand(cmd.path)
		if isDisplayPath(cmd.path) {
			pathEntries = append(pathEntries, grammar.DisplayPathEntry{
				Command: cmd.path,
				Node:    cmd.node,
			})
			if cmd.pipeLayerReached {
				metaEntries = append(metaEntries, grammar.DisplayMetadataEntry{
					Command:          cmd.path,
					PipeLayerReached: true,
					ShapeDeclared:    declared.ShapeDeclared,
					Shape:            declared.Shape,
					ColumnOrders:     len(declared.Columns),
				})
			}
		}
		if len(declared.Operations) > 0 || len(declared.Aliases) > 0 {
			result.PipeDeclarationsChecked++
			if len(declared.Operations) > 0 {
				pipeEntries = append(pipeEntries, grammar.PipeNamingEntry{
					Command:    cmd.path,
					Operations: declared.Operations,
				})
			}
			if len(declared.Aliases) > 0 {
				aliasEntries = append(aliasEntries, grammar.PipeAliasEntry{
					Command:      cmd.path,
					Aliases:      declared.Aliases,
					ColumnOrders: declared.Columns,
				})
			}
		}
	}

	result.DisplayMetadataChecked = len(metaEntries)
	result.DisplayPathPurityChecked = len(pathEntries)

	if result.DisplayMetadataChecked == 0 {
		return fmt.Errorf("gate 1 checked 0 piped display commands under %s: the command surface was not read", tree)
	}
	if result.DisplayPathPurityChecked == 0 {
		return fmt.Errorf("gate 2 checked 0 display commands under %s: the command surface was not read", tree)
	}
	if result.PipeDeclarationsChecked == 0 {
		return fmt.Errorf("gate 3 checked 0 commands with declared pipe operations or aliases under %s: the declaration registries were not read", tree)
	}

	metaOpen, metaDebt := partitionDisplayDebt(grammar.CheckDisplayMetadata(metaEntries), displayMetadataDebt)
	pathOpen, pathDebt := partitionDisplayDebt(grammar.CheckDisplayPathPurity(pathEntries), displayPathDebt)

	pipeFindings := grammar.CheckPipeNaming(pipeEntries)
	pipeFindings = append(pipeFindings, grammar.CheckPipeAliasFields(aliasEntries)...)
	pipeOpen, pipeDebt := partitionDisplayDebt(pipeFindings, pipeNamingDebt)

	result.DisplayMetadataDebt = metaDebt
	result.DisplayPathDebt = pathDebt
	result.PipeNamingDebt = pipeDebt

	open := make([]grammar.DisplayGateFinding, 0, len(metaOpen)+len(pathOpen)+len(pipeOpen))
	open = append(open, metaOpen...)
	open = append(open, pathOpen...)
	open = append(open, pipeOpen...)
	sort.Slice(open, func(i, j int) bool {
		if open[i].Rule != open[j].Rule {
			return open[i].Rule < open[j].Rule
		}
		if open[i].Command != open[j].Command {
			return open[i].Command < open[j].Command
		}
		return open[i].Item < open[j].Item
	})
	result.DisplayFindings = open
	return nil
}

// collectVisibleCommands joins visible commands from the YANG command tree,
// compiled-in plugin registrations, and non-le local commands into a single
// deterministic sorted slice, matching clicatalog.Collect's discovery scope.
func collectVisibleCommands(commandTree *command.Node) []visibleCommand {
	handledWire := make(map[string]bool)
	for _, reg := range pluginserver.AllBuiltinRPCs() {
		if reg.Handler != nil {
			handledWire[reg.WireMethod] = true
		}
	}

	daemonServed := make(map[string]bool)
	byPath := make(map[string]visibleCommand)

	var walkTree func(node *command.Node, prefix string)
	walkTree = func(node *command.Node, prefix string) {
		if node == nil {
			return
		}
		for name, child := range node.Children {
			path := name
			if prefix != "" {
				var tb textbuf.Buffer
				path = tb.Str(prefix).Byte(' ').Str(name).String()
			}
			if child.WireMethod != "" {
				collectYANGCommand(commandTree, path, child, handledWire, daemonServed, byPath)
			}
			walkTree(child, path)
		}
	}
	walkTree(commandTree, "")

	for _, registration := range pluginregistry.AllWithoutYANG() {
		for i := range registration.Commands {
			decl := &registration.Commands[i]
			if decl.Hidden {
				continue
			}
			path := normalizeGrammarPath(decl.Name)
			if path == "" {
				continue
			}
			fields := strings.Fields(path)
			if command.HiddenAtPath(commandTree, fields) {
				continue
			}
			daemonServed[path] = true
			if _, exists := byPath[path]; exists {
				continue
			}
			byPath[path] = visibleCommand{
				path: path,
				node: command.FindNode(commandTree, fields),
			}
		}
	}

	for _, local := range command.ListLocal() {
		path := normalizeGrammarPath(local.Path)
		if path == "" {
			continue
		}
		if strings.HasPrefix(path, "le ") {
			continue
		}
		fields := strings.Fields(path)
		if command.HiddenAtPath(commandTree, fields) {
			continue
		}
		if _, exists := byPath[path]; exists {
			continue
		}
		byPath[path] = visibleCommand{
			path: path,
			node: command.FindNode(commandTree, fields),
		}
	}

	paths := make([]string, 0, len(byPath))
	for path := range byPath {
		paths = append(paths, path)
	}
	slices.Sort(paths)

	daemonLookup := func(candidate string) bool { return daemonServed[candidate] }
	out := make([]visibleCommand, 0, len(paths))
	for _, path := range paths {
		entry := byPath[path]
		entry.pipeLayerReached = command.PipeLayerReached(path, daemonLookup)
		out = append(out, entry)
	}
	return out
}

// collectYANGCommand adds one visible, non-exempt, non-modifier YANG command
// node into byPath and records whether a builtin RPC handler serves it.
func collectYANGCommand(
	commandTree *command.Node,
	path string,
	child *command.Node,
	handledWire, daemonServed map[string]bool,
	byPath map[string]visibleCommand,
) {
	if child.Modifier != command.ModifierNone {
		return
	}
	if _, exempt := grammar.ExemptCategory(child.WireMethod); exempt {
		return
	}
	fields := strings.Fields(path)
	if command.HiddenAtPath(commandTree, fields) {
		return
	}
	if handledWire[child.WireMethod] {
		daemonServed[path] = true
	}
	byPath[path] = visibleCommand{path: path, node: child}
}

// isDisplayPath reports whether path starts with a display verb (`show` or
// `monitor`).
func isDisplayPath(path string) bool {
	if strings.HasPrefix(path, command.VerbShow+" ") {
		return true
	}
	return strings.HasPrefix(path, command.VerbMonitor+" ")
}

// normalizeGrammarPath trims, collapses spaces, and lowercases a command path.
func normalizeGrammarPath(path string) string {
	fields := strings.Fields(path)
	if len(fields) == 0 {
		return ""
	}
	return strings.ToLower(textbuf.Join(fields, " "))
}

// partitionDisplayDebt splits findings into open (failing) violations and
// tracked debt entries, mirroring Feeder 7's partitionDebt: an unlisted
// violation fails the gate, while a resolved debt entry reports Present == 0
// (`FIXED, delete this entry`) without failing the gate.
func partitionDisplayDebt(
	findings []grammar.DisplayGateFinding,
	ledger map[displayDebtKey]string,
) ([]grammar.DisplayGateFinding, []DisplayDebt) {
	var open []grammar.DisplayGateFinding
	present := make(map[displayDebtKey]int, len(ledger))
	for _, finding := range findings {
		key := displayDebtKey{
			Rule:    finding.Rule,
			Command: finding.Command,
			Item:    finding.Item,
		}
		if _, tracked := ledger[key]; tracked {
			present[key]++
			continue
		}
		open = append(open, finding)
	}

	keys := make([]displayDebtKey, 0, len(ledger))
	for key := range ledger {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].Rule != keys[j].Rule {
			return keys[i].Rule < keys[j].Rule
		}
		if keys[i].Command != keys[j].Command {
			return keys[i].Command < keys[j].Command
		}
		return keys[i].Item < keys[j].Item
	})

	debt := make([]DisplayDebt, 0, len(keys))
	for _, key := range keys {
		debt = append(debt, DisplayDebt{
			Entry:   formatDisplayDebtKey(key),
			Reason:  ledger[key],
			Tracked: 1,
			Present: present[key],
		})
	}

	sort.Slice(open, func(i, j int) bool {
		if open[i].Rule != open[j].Rule {
			return open[i].Rule < open[j].Rule
		}
		if open[i].Command != open[j].Command {
			return open[i].Command < open[j].Command
		}
		return open[i].Item < open[j].Item
	})
	return open, debt
}
