// Design: docs/architecture/address-group-owner.md -- persisted per-name, per-family DNS answer cache
// Related: dns_schedule.go -- arms each DNS (group, name, family) unit from stored ExpiresAt
// Related: datasets.go -- publishes aggregated DNS addresses as a raw policygroup.Dataset

package addressgroup

import (
	"context"
	"encoding/json"
	"errors"
	"hash/fnv"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	mdns "github.com/miekg/dns"

	"github.com/ze-software/ze/internal/component/resolve/dns"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	// maxAddressesPerName caps how many addresses one DNS name may contribute
	// per address family, preventing a hijacked RRset from flooding a group.
	maxAddressesPerName = 64

	// savedOutageWithoutReply is the persisted status when a DNS query received
	// no reply (transport error or timeout).
	savedOutageWithoutReply = "unspecified"

	// issueReportTimeout bounds one SDK RaiseIssue/ClearIssue call.
	issueReportTimeout = 5 * time.Second

	// issueSubjectHashLen is '~' plus 8 hex digits of FNV-1a for truncated subjects.
	issueSubjectHashLen = 1 + 8
)

// dnsFamily pairs one address family's DNS RR type, key label, and IPv4 flag.
type dnsFamily struct {
	qtype uint16
	label string
	isV4  bool
}

const (
	familyLabelV4 = "ipv4"
	familyLabelV6 = "ipv6"
	rirTypeASN    = "asn"
)

var (
	familyV4    = dnsFamily{qtype: mdns.TypeA, label: familyLabelV4, isV4: true}
	familyV6    = dnsFamily{qtype: mdns.TypeAAAA, label: familyLabelV6, isV4: false}
	dnsFamilies = [2]dnsFamily{familyV4, familyV6}
)

// dnsNameKey identifies one DNS name inside one group, in one address family.
type dnsNameKey struct {
	group  string
	name   string
	family dnsFamily
}

// resolvedName is the persisted last-good DNS answer for one (group, name, family).
type resolvedName struct {
	Addresses    []string  `json:"addresses"`
	ResolvedAt   time.Time `json:"resolved-at"`
	Status       string    `json:"status,omitzero"`
	FailingSince time.Time `json:"failing-since,omitzero"`
	ExpiresAt    time.Time `json:"expires-at,omitzero"`
}

func (r resolvedName) failing() bool { return !r.FailingSince.IsZero() }

// unsavedAnswer records a DNS unit whose last answer could not be written to
// the daemon state store.
type unsavedAnswer struct {
	err error
	at  time.Time
}

// unsavedUnit pairs a DNS unit key with its unsaved write failure.
type unsavedUnit struct {
	key     dnsNameKey
	failure unsavedAnswer
}

// issueReporter is the subset of *sdk.Plugin used to raise and clear report-bus
// warnings in both internal and forked placements.
type issueReporter interface {
	RaiseIssue(ctx context.Context, issue sdk.Issue) error
	ClearIssue(ctx context.Context, code, subject string) error
}

// stateIO is the subset of *sdk.Plugin state RPCs used by the address-group owner.
type stateIO interface {
	StateGet(ctx context.Context, key string) ([]byte, bool, error)
	StatePut(ctx context.Context, key string, data []byte) error
	StateRemove(ctx context.Context, key string) error
	StateList(ctx context.Context, prefix string) ([]string, error)
	StateIncrement(ctx context.Context, key string) (uint32, error)
}

// dnsStore holds per-(group, name, family) DNS answers backed by the daemon's
// state store under meta/address-group/dns/{group}/{name}/{family}.
// Safe for concurrent use.
type dnsStore struct {
	mu         sync.RWMutex
	entries    map[dnsNameKey]resolvedName
	unreadable []dnsNameKey
	unsaved    map[dnsNameKey]unsavedAnswer
	state      stateIO

	issues   issueReporter
	reportMu sync.Mutex
	raised   map[dnsNameKey]struct{}
}

func newDNSStore(state stateIO) *dnsStore {
	return &dnsStore{
		state:   state,
		entries: make(map[dnsNameKey]resolvedName),
		unsaved: make(map[dnsNameKey]unsavedAnswer),
		raised:  make(map[dnsNameKey]struct{}),
	}
}

func (s *dnsStore) setIssues(issues issueReporter) {
	s.reportMu.Lock()
	s.issues = issues
	s.reportMu.Unlock()
}

func dnsUnitKey(key dnsNameKey) string {
	return policygroup.DNSAnswerKey(key.group, key.name, key.family.label)
}

// decodeSavedAnswer validates a stored DNS answer JSON record for fam.
func decodeSavedAnswer(data []byte, fam dnsFamily) (resolvedName, error) {
	var value resolvedName
	if err := json.Unmarshal(data, &value); err != nil {
		return resolvedName{}, err
	}
	if value.ResolvedAt.IsZero() {
		return resolvedName{}, errors.New("stored DNS answer lacks its resolution time")
	}
	status := dns.ParseStatus(value.Status)
	if value.failing() {
		if status.Authoritative() {
			return resolvedName{}, errors.New("stored DNS outage carries an authoritative status")
		}
		if status == dns.StatusUnspecified && value.Status != savedOutageWithoutReply {
			var tb textbuf.Buffer
			return resolvedName{}, errors.New(tb.Str("stored DNS outage has unknown status ").Quoted(value.Status).String())
		}
	} else if !status.Authoritative() {
		return resolvedName{}, errors.New("stored DNS record has neither an authoritative answer nor an outage marker")
	}
	if status == dns.StatusNameError && len(value.Addresses) != 0 {
		return resolvedName{}, errors.New("stored NXDOMAIN answer includes addresses")
	}
	if len(value.Addresses) > maxAddressesPerName {
		var tb textbuf.Buffer
		return resolvedName{}, errors.New(tb.Str("stored DNS answer exceeds ").Int(maxAddressesPerName).Str(" addresses").String())
	}
	for _, text := range value.Addresses {
		addr, err := netip.ParseAddr(text)
		if err != nil {
			var tb textbuf.Buffer
			return resolvedName{}, errors.New(tb.Str("invalid stored DNS address ").Quoted(text).Str(": ").Err(err).String())
		}
		if addr.Is4() != fam.isV4 {
			var tb textbuf.Buffer
			return resolvedName{}, errors.New(tb.Str("stored DNS address ").Quoted(text).Str(" does not belong to ").Str(fam.label).String())
		}
		if addr.Zone() != "" {
			var tb textbuf.Buffer
			return resolvedName{}, errors.New(tb.Str("stored DNS address ").Quoted(text).Str(" has an interface zone").String())
		}
	}
	return value, nil
}

// open loads every persisted DNS answer for the configured DNS groups.
func (s *dnsStore) open(ctx context.Context, groups []groupConfig) {
	s.mu.RLock()
	state := s.state
	s.mu.RUnlock()
	if state == nil {
		return
	}

	entries := make(map[dnsNameKey]resolvedName)
	configured := make(map[dnsNameKey]bool)
	var unreadable []dnsNameKey

	for i := range groups {
		g := &groups[i]
		if g.Source.Kind != sourceKindDNS {
			continue
		}
		for _, name := range g.DNSNames {
			for _, fam := range dnsFamilies {
				unit := dnsNameKey{group: g.Name, name: name, family: fam}
				configured[unit] = true
				data, found, readErr := state.StateGet(ctx, dnsUnitKey(unit))
				if readErr != nil {
					unreadable = append(unreadable, unit)
					logger().Warn("address-group: stored DNS answer could not be read; the name reads as unresolved",
						"group", g.Name, "name", name, "family", fam.label, "error", readErr,
						"code", codeAddressGroupUnreadable, "fix", updateFix(g.Name))
					continue
				}
				if !found {
					continue
				}
				val, decErr := decodeSavedAnswer(data, fam)
				if decErr != nil {
					unreadable = append(unreadable, unit)
					logger().Warn("address-group: stored DNS answer could not be decoded; the name reads as unresolved",
						"group", g.Name, "name", name, "family", fam.label, "error", decErr,
						"code", codeAddressGroupUnreadable, "fix", updateFix(g.Name))
					continue
				}
				entries[unit] = val
			}
		}
	}

	s.mu.Lock()
	s.entries = entries
	s.unreadable = unreadable
	for unit := range s.unsaved {
		if !configured[unit] {
			delete(s.unsaved, unit)
		}
	}
	s.mu.Unlock()
	s.syncAllIssues()
}

// get returns the cached answer for unit, or false when never recorded.
func (s *dnsStore) get(key dnsNameKey) (resolvedName, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	val, ok := s.entries[key]
	return val, ok
}

// expiry returns the stored expiry of unit, or false when absent or zero.
func (s *dnsStore) expiry(key dnsNameKey) (time.Time, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	entry, ok := s.entries[key]
	if !ok {
		return time.Time{}, false
	}
	if entry.ExpiresAt.IsZero() {
		return time.Time{}, false
	}
	return entry.ExpiresAt, true
}

// put persists value under unit's key before updating memory. If the store write
// fails, memory stays unchanged and the failure is recorded for doctor and
// raised on the report bus.
func (s *dnsStore) put(ctx context.Context, key dnsNameKey, value resolvedName, now time.Time) error {
	err := s.write(ctx, key, value)
	defer s.syncIssue(key)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.unsaved[key] = unsavedAnswer{err: err, at: now}
		return err
	}
	s.entries[key] = value
	delete(s.unsaved, key)
	s.unreadable = slices.DeleteFunc(s.unreadable, func(u dnsNameKey) bool { return u == key })
	return nil
}

func (s *dnsStore) write(ctx context.Context, key dnsNameKey, value resolvedName) error {
	data, err := json.Marshal(&value)
	if err != nil {
		return err
	}
	s.mu.RLock()
	state := s.state
	s.mu.RUnlock()
	if state == nil {
		return errors.New("address-group: state store is unavailable")
	}
	return state.StatePut(ctx, dnsUnitKey(key), data)
}

// purge removes all stored DNS answers for groupName/names from store and memory.
func (s *dnsStore) purge(ctx context.Context, groupName string, names []string) error {
	defer s.syncAllIssues()
	s.mu.Lock()
	state := s.state
	s.mu.Unlock()
	if state == nil {
		return errors.New("address-group: state store is unavailable")
	}

	for _, name := range names {
		for _, fam := range dnsFamilies {
			unit := dnsNameKey{group: groupName, name: name, family: fam}
			s.mu.Lock()
			delete(s.unsaved, unit)
			s.mu.Unlock()
			if err := state.StateRemove(ctx, dnsUnitKey(unit)); err != nil {
				return err
			}
			s.mu.Lock()
			delete(s.entries, unit)
			s.unreadable = slices.DeleteFunc(s.unreadable, func(u dnsNameKey) bool { return u == unit })
			s.mu.Unlock()
		}
	}
	return nil
}

// enforceable reports whether g has at least one resolved address or every
// configured name has a recorded authoritative answer for both families.
func (s *dnsStore) enforceable(g groupConfig) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.enforceableLocked(g)
}

// enforceableLocked MUST be called with s.mu held for read or write.
func (s *dnsStore) enforceableLocked(g groupConfig) bool {
	complete := len(g.DNSNames) != 0
	for _, name := range g.DNSNames {
		for _, fam := range dnsFamilies {
			answer, recorded := s.entries[dnsNameKey{group: g.Name, name: name, family: fam}]
			if len(answer.Addresses) > 0 {
				return true
			}
			complete = complete && recorded
		}
	}
	return complete
}

// groupPrefixes snapshots one DNS group's aggregated raw IPv4 and IPv6
// prefixes, its raw family presence bitmap, and whether it is enforceable.
// A complete negative result returns (nil, nil, 0, true).
func (s *dnsStore) groupPrefixes(g groupConfig) (v4, v6 []netip.Prefix, rawFamilies uint8, enforceable bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.enforceableLocked(g) {
		return nil, nil, 0, false
	}
	v4 = s.groupFamilyPrefixesLocked(g.Name, g.DNSNames, familyV4)
	v6 = s.groupFamilyPrefixesLocked(g.Name, g.DNSNames, familyV6)
	if len(v4) > 0 {
		rawFamilies |= policygroup.FamilyBitIPv4
	}
	if len(v6) > 0 {
		rawFamilies |= policygroup.FamilyBitIPv6
	}
	return v4, v6, rawFamilies, true
}

func (s *dnsStore) groupFamilyPrefixesLocked(groupName string, names []string, fam dnsFamily) []netip.Prefix {
	seen := make(map[netip.Prefix]struct{})
	var out []netip.Prefix
	for _, name := range names {
		for _, text := range s.entries[dnsNameKey{group: groupName, name: name, family: fam}].Addresses {
			addr, err := netip.ParseAddr(text)
			if err != nil {
				continue
			}
			prefix := netip.PrefixFrom(addr, addr.BitLen())
			if _, dup := seen[prefix]; dup {
				continue
			}
			seen[prefix] = struct{}{}
			out = append(out, prefix)
		}
	}
	sortPrefixes(out)
	return out
}

// entriesFor returns a copy of every recorded DNS unit for g.
func (s *dnsStore) entriesFor(g groupConfig) map[dnsNameKey]resolvedName {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[dnsNameKey]resolvedName)
	for _, name := range g.DNSNames {
		for _, fam := range dnsFamilies {
			key := dnsNameKey{group: g.Name, name: name, family: fam}
			if val, ok := s.entries[key]; ok {
				out[key] = val
			}
		}
	}
	return out
}

// provenance maps each resolved address (both bare IP and host-prefix spelling)
// of groupName to the first sorted DNS name that supplied it.
func (s *dnsStore) provenance(groupName string, names []string) map[string]string {
	sorted := slices.Clone(names)
	slices.Sort(sorted)

	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make(map[string]string)
	for _, name := range sorted {
		for _, fam := range dnsFamilies {
			for _, addrText := range s.entries[dnsNameKey{group: groupName, name: name, family: fam}].Addresses {
				if _, taken := out[addrText]; !taken {
					out[addrText] = name
				}
				if addr, err := netip.ParseAddr(addrText); err == nil {
					hostPrefix := netip.PrefixFrom(addr, addr.BitLen()).String()
					if _, taken := out[hostPrefix]; !taken {
						out[hostPrefix] = name
					}
				}
			}
		}
	}
	return out
}

func (s *dnsStore) unreadableFor(groupName string) []dnsNameKey {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []dnsNameKey
	for _, key := range s.unreadable {
		if key.group == groupName {
			out = append(out, key)
		}
	}
	return out
}

func (s *dnsStore) unsavedFor() []unsavedUnit {
	s.mu.RLock()
	out := make([]unsavedUnit, 0, len(s.unsaved))
	for key, failure := range s.unsaved {
		out = append(out, unsavedUnit{key: key, failure: failure})
	}
	s.mu.RUnlock()
	slices.SortFunc(out, func(a, b unsavedUnit) int {
		if c := strings.Compare(a.key.group, b.key.group); c != 0 {
			return c
		}
		if c := strings.Compare(a.key.name, b.key.name); c != 0 {
			return c
		}
		return strings.Compare(a.key.family.label, b.key.family.label)
	})
	return out
}

func (s *dnsStore) syncIssue(key dnsNameKey) {
	s.reportMu.Lock()
	defer s.reportMu.Unlock()
	if s.issues == nil {
		return
	}
	s.syncIssueLocked(key)
}

func (s *dnsStore) syncAllIssues() {
	s.reportMu.Lock()
	defer s.reportMu.Unlock()
	if s.issues == nil {
		return
	}
	s.mu.RLock()
	units := make([]dnsNameKey, 0, len(s.unsaved)+len(s.raised))
	for key := range s.unsaved {
		units = append(units, key)
	}
	s.mu.RUnlock()
	for key := range s.raised {
		units = append(units, key)
	}
	for _, key := range units {
		s.syncIssueLocked(key)
	}
}

func (s *dnsStore) syncIssueLocked(key dnsNameKey) {
	s.mu.RLock()
	failure, unsaved := s.unsaved[key]
	s.mu.RUnlock()
	_, raised := s.raised[key]
	if unsaved {
		if raised {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), issueReportTimeout)
		defer cancel()
		err := s.issues.RaiseIssue(ctx, sdk.Issue{
			Severity: rpc.ReportWarning,
			Code:     codeAddressGroupUnsaved,
			Subject:  dnsIssueSubject(key),
			Message:  cutAtRune(unsavedDNSMessage(unsavedUnit{key: key, failure: failure}), rpc.ReportMessageMax),
			Fix:      updateFix(key.group),
		})
		if err != nil {
			logger().Warn("address-group: unsaved DNS answer warning could not be raised on report bus",
				"group", key.group, "name", key.name, "family", key.family.label, "error", err,
				"code", codeAddressGroupUnsaved, "fix", updateFix(key.group))
			return
		}
		s.raised[key] = struct{}{}
		return
	}
	if !raised {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), issueReportTimeout)
	defer cancel()
	if err := s.issues.ClearIssue(ctx, codeAddressGroupUnsaved, dnsIssueSubject(key)); err != nil {
		logger().Warn("address-group: saved DNS answer warning could not be cleared on report bus",
			"group", key.group, "name", key.name, "family", key.family.label, "error", err,
			"code", codeAddressGroupUnsaved, "fix", updateFix(key.group))
		return
	}
	delete(s.raised, key)
}

func dnsIssueSubject(key dnsNameKey) string {
	var tb textbuf.Buffer
	tb.Str(key.group).Byte(' ').Str(key.family.label).Byte(' ').Str(key.name)
	subject := tb.String()
	if len(subject) <= rpc.ReportSubjectMax {
		return subject
	}
	hash := fnv.New32a()
	_, _ = hash.Write([]byte(key.name)) //nolint:errcheck // hash.Hash.Write never returns an error
	var cut textbuf.Buffer
	cut.Str(cutAtRune(subject, rpc.ReportSubjectMax-issueSubjectHashLen)).Byte('~').Hex(hash.Sum(nil))
	return cut.String()
}

func cutAtRune(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut]
}

// addressesFromRecords parses DNS A/AAAA records for fam, deduplicates, sorts,
// and caps them at maxAddressesPerName.
func addressesFromRecords(records []string, fam dnsFamily) (addresses []string, truncated bool) {
	seen := make(map[string]struct{}, min(len(records), maxAddressesPerName))
	for _, record := range records {
		addr, err := netip.ParseAddr(record)
		if err != nil {
			continue
		}
		if addr.Is4() != fam.isV4 {
			continue
		}
		if addr.Zone() != "" {
			continue
		}
		canonical := addr.String()
		if _, dup := seen[canonical]; dup {
			continue
		}
		if len(addresses) >= maxAddressesPerName {
			slices.Sort(addresses)
			return addresses, true
		}
		seen[canonical] = struct{}{}
		addresses = append(addresses, canonical)
	}
	slices.Sort(addresses)
	return addresses, false
}

func sameStrings(a, b []string) bool {
	return slices.Equal(a, b)
}
