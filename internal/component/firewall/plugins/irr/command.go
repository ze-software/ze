// Design: docs/architecture/firewall/firewall-irr.md -- CLI command handlers (show firewall irr)
//
// The two show verbs answer what the firewall enforces: the copy of each
// reference the reader read from the irr plugin's store. Fetching and removing
// a stored list are the irr plugin's `update irr` and `clear irr`.

package irr

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	statusDone           = "done"
	statusError          = "error"
	fixShowIRRPrefixPipe = "show firewall irr prefix | limit name <asn-or-as-set>"
)

func (plug *irrPlugin) handleCommand(command string, _ []string, pipe []sdk.PipeOperation) (string, any, error) {
	switch command {
	case cmdShowIRR:
		return plug.showIRR()
	case cmdShowIRRPrefix:
		return plug.showIRRPrefix(pipe)
	}
	return statusError, nil, errors.New("unknown command")
}

// showIRR answers one entry per configured reference, in name order: what is
// enforced for it, and where that copy came from.
func (plug *irrPlugin) showIRR() (string, any, error) {
	plug.mu.RLock()
	defer plug.mu.RUnlock()
	names := make([]string, 0, len(plug.refs))
	for name := range plug.refs {
		names = append(names, name)
	}
	slices.Sort(names)

	b := textbuf.Get()
	defer b.Release()
	b.Str(`{"entries":[`)
	now := time.Now()
	for i, name := range names {
		if i > 0 {
			b.Byte(',')
		}
		writeShowEntry(b, plug.refs[name], now)
	}
	b.Str(`]}`)
	return statusDone, json.RawMessage(b.String()), nil
}

// writeShowEntry writes one reference's entry. "status" is the operator's
// answer to "what does this rule enforce": ok, stale (the last refresh learned
// nothing and the stored prefixes stay in force), oversized (one family holds
// more prefixes than a firewall set takes, so the rules naming it are not in
// the kernel), unreadable (a stored value exists and cannot be used; the copy
// read before stays enforced) or missing (nothing is stored, so the rules
// naming it are held back).
func writeShowEntry(b *textbuf.Buffer, st *refState, now time.Time) {
	b.Str(`{"name":`).Quoted(st.ref.Name)
	if st.ref.IsASSet {
		b.Str(`,"type":"as-set"`)
	} else {
		b.Str(`,"type":"asn"`)
	}
	copied := st.copy
	switch {
	case st.keyErr != "":
		b.Str(`,"status":"unreadable","error":`).Quoted(st.keyErr)
	case st.readErr != "":
		b.Str(`,"status":"unreadable","error":`).Quoted(st.readErr)
	case copied == nil:
		b.Str(`,"status":"missing"`)
	case oversizedEntryError(st.ref.Name, copied.entry) != nil:
		b.Str(`,"status":"oversized"`)
	case copied.entry.Stale():
		b.Str(`,"status":"stale"`)
	default:
		b.Str(`,"status":"ok"`)
	}
	if copied == nil {
		b.Str(`,"ipv4-count":0,"ipv6-count":0}`)
		return
	}
	entry := copied.entry
	b.Str(`,"as-set":`).Quoted(copied.asSet)
	b.Str(`,"server":`).Quoted(copied.pointer.Server)
	b.Str(`,"generation":`).Uint32(copied.pointer.Generation)
	b.Str(`,"ipv4-count":`).Int(int64(len(entry.IPv4)))
	b.Str(`,"ipv6-count":`).Int(int64(len(entry.IPv6)))
	if !copied.checkedAt.IsZero() {
		b.Str(`,"checked-at":"`).Str(copied.checkedAt.UTC().Format(time.RFC3339)).Byte('"')
	}
	if !entry.RefreshedAt.IsZero() {
		b.Str(`,"refreshed-at":"`).Str(entry.RefreshedAt.UTC().Format(time.RFC3339)).Byte('"')
		b.Str(`,"data-age-seconds":`).Int(int64(now.Sub(entry.RefreshedAt).Seconds()))
	}
	if entry.Stale() {
		b.Str(`,"stale-since":"`).Str(entry.StaleSince.UTC().Format(time.RFC3339)).Byte('"')
	}
	b.Byte('}')
}

// showIRRPrefix answers the prefixes enforced for every configured reference
// when called bare, or for one configured reference when narrowed with
// `| limit name <asn-or-as-set>`. The name is the one the config spells; an
// AS-SET matches in any case. A word typed after the command reaches the
// plugin already rewritten into that pipe by the daemon's dispatcher, which
// judged the value by the name kind; a name no enforced reference matches is
// refused here, listing the enforced ones.
func (plug *irrPlugin) showIRRPrefix(pipe []sdk.PipeOperation) (string, any, error) {
	name, err := limitNameFromPipe(pipe)
	if err != nil {
		return statusError, nil, err
	}

	plug.mu.RLock()
	defer plug.mu.RUnlock()

	if name == "" {
		names := make([]string, 0, len(plug.refs))
		for refName, st := range plug.refs {
			if st.copy != nil {
				names = append(names, refName)
			}
		}
		slices.Sort(names)

		b := textbuf.Get()
		defer b.Release()
		b.Str(`{"entries":[`)
		for i, refName := range names {
			if i > 0 {
				b.Byte(',')
			}
			writePrefixEntry(b, plug.refs[refName])
		}
		b.Str(`]}`)
		return statusDone, json.RawMessage(b.String()), nil
	}

	st := plug.refs[name]
	if st == nil {
		for refName, candidate := range plug.refs {
			if strings.EqualFold(refName, name) {
				st = candidate
				break
			}
		}
	}
	if st == nil {
		return statusError, nil, notEnforcedRefusal(plug.refs, name)
	}
	if st.copy == nil {
		return statusError, nil, notEnforcedRefusal(plug.refs, name)
	}

	b := textbuf.Get()
	defer b.Release()
	writePrefixEntry(b, st)
	return statusDone, json.RawMessage(b.String()), nil
}

// notEnforcedRefusal refuses `| limit name <name>` for a reference with no
// enforced list, naming the references that have one, so an unknown name is
// never answered with no rows. The caller holds plug.mu.
func notEnforcedRefusal(refs map[string]*refState, name string) error {
	enforced := make([]string, 0, len(refs))
	for refName, st := range refs {
		if st.copy != nil {
			enforced = append(enforced, refName)
		}
	}
	slices.Sort(enforced)
	var why textbuf.Buffer
	why.Str("no firewall rule names it, or nothing is stored for it; ")
	if len(enforced) == 0 {
		why.Str("no list is enforced")
	} else {
		why.Str("lists are enforced for ").Str(textbuf.Join(enforced, ", "))
	}
	return opererr.New("firewall irr: no list is enforced for "+name, why.String(), cmdShowIRR)
}

// writePrefixEntry writes one enforced reference's IPv4 and IPv6 prefix lists.
func writePrefixEntry(b *textbuf.Buffer, st *refState) {
	entry := st.copy.entry
	b.Str(`{"name":`).Quoted(st.ref.Name)
	b.Str(`,"as-set":`).Quoted(st.copy.asSet)
	b.Str(`,"ipv4":[`)
	for i, p := range entry.IPv4 {
		if i > 0 {
			b.Byte(',')
		}
		b.Byte('"').Prefix(p).Byte('"')
	}
	b.Str(`],"ipv6":[`)
	for i, p := range entry.IPv6 {
		if i > 0 {
			b.Byte(',')
		}
		b.Byte('"').Prefix(p).Byte('"')
	}
	b.Str(`]}`)
}

// limitNameFromPipe extracts a single `| limit name <val>` target from pipe,
// refusing unsupported operations, unknown keys, or repeated limit filters.
// The value itself was judged by the name kind in the daemon's dispatcher, so
// an empty value never arrives.
func limitNameFromPipe(pipe []sdk.PipeOperation) (string, error) {
	var wanted string
	for _, op := range pipe {
		if !strings.EqualFold(op.Name, pipeOpLimit) {
			return "", opererr.New(
				"show firewall irr prefix: unsupported pipe operation "+op.Name,
				"only limit name is supported on show firewall irr prefix",
				fixShowIRRPrefixPipe,
			)
		}
		if len(op.Args) != 2 {
			return "", opererr.New(
				"show firewall irr prefix: limit requires key and value",
				"provide limit name followed by an ASN or AS-SET name",
				fixShowIRRPrefixPipe,
			)
		}
		if !strings.EqualFold(op.Args[0], limitKeyName) {
			return "", opererr.New(
				"show firewall irr prefix: unknown limit key "+op.Args[0],
				"valid limit keys for show firewall irr prefix: name",
				fixShowIRRPrefixPipe,
			)
		}
		if wanted != "" {
			return "", opererr.New(
				"show firewall irr prefix: multiple limit name filters are not supported",
				"show firewall irr prefix narrows to one reference name at a time",
				fixShowIRRPrefixPipe,
			)
		}
		wanted = op.Args[1]
	}
	return wanted, nil
}
