// Design: docs/architecture/address-group-owner.md -- dataset publication, clear tombstones, and daemon resolver
// Related: owner.go -- single schedule worker driving reads, publishes, and clears
// Related: internal/core/policygroup/dataset.go -- raw binary dataset codec
// Related: internal/core/policygroup/pointer.go -- JSON pointer and tombstone codec

package addressgroup

import (
	"context"
	"encoding/hex"
	"errors"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/resolve/irr"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/zefs"
)

// noticeSink emits address-group:dataset-stored notices to the daemon EventBus.
type noticeSink interface {
	EmitEvent(ctx context.Context, namespace, eventType, direction, peerAddress, event string) (int, error)
}

// publishMeta carries HTTP validators, outcome, and parse diagnostics attached
// to a pointer update.
type publishMeta struct {
	etag          string
	lastModified  string
	unparsedLines int
	firstBadLine  string
	outcome       string
	changeName    string
	changeFamily  string
	changeStatus  string
	changeOld     []string
	changeNew     []string
}

// loadStored reads all stored pointers, their datasets, DNS answers, and RIR
// manifests/chunks from the daemon state store at startup, pauses durably
// tombstoned groups, rebuilds pending country groups from persisted RIR inputs,
// and removes orphan datasets no valid pointer names.
func (o *owner) loadStored(ctx context.Context) {
	unread, listed := o.readPointers(ctx)
	if listed {
		o.removeUnpointed(ctx, unread)
	}
	o.dns.open(ctx, o.cfg.groups)
	// Sync durable clear tombstones into schedule pauses so a restart with the
	// source down never repopulates or polls a cleared group until update.
	for name := range o.pointers {
		if o.pointers[name].Removed {
			o.sched.pauseGroup(name)
		}
	}
	if o.cfg.hasCountryGroups() {
		o.rir.loadAll(ctx)
		o.backfillCountryPointerDigests(ctx)
		o.logCountryGroupsAtStart()
		if o.cfg.allRIRSourcesUsable() && o.rir.allReady(o.cfg.rirSources) {
			o.rebuildPendingCountryGroups(ctx, o.clock())
		}
	} else {
		o.rir.gcUnusedAll(ctx)
	}
	// Startup absorbPendingConfig ran installConfig before stored pointers, DNS
	// answers, and RIR manifests were loaded, arming immediate due=now entries.
	// Clear those pre-load entries so rearmSchedule computes due times from the
	// loaded persistent state rather than polling fresh stored copies at boot.
	o.sched.clearDue()
	o.rearmSchedule()
}

func (o *owner) readPointers(ctx context.Context) (unread map[string]bool, listed bool) {
	if o.state == nil {
		return nil, false
	}
	keys, err := o.state.StateList(ctx, policygroup.PointerPrefix)
	if err != nil {
		o.recordProblem(policygroup.PointerPrefix, codeAddressGroupUnreadable, err, cmdShowAddressGroup)
		logger().Warn("address-group: failed to list stored pointers",
			"error", err, "code", codeAddressGroupUnreadable, "fix", cmdShowAddressGroup)
		return nil, false
	}
	o.clearProblem(policygroup.PointerPrefix, codeAddressGroupUnreadable)
	unread = make(map[string]bool)

	for _, key := range keys {
		group := strings.TrimPrefix(key, policygroup.PointerPrefix)
		raw, found, readErr := o.state.StateGet(ctx, key)
		if readErr != nil {
			unread[group] = true
			fix := o.fixForGroupName(group)
			o.recordProblem(key, codeAddressGroupUnreadable, readErr, fix)
			logger().Warn("address-group: stored pointer could not be read",
				"group", group, "key", key, "error", readErr,
				"code", codeAddressGroupUnreadable, "fix", fix)
			continue
		}
		if !found {
			continue
		}
		ptr, decErr := policygroup.DecodePointer(raw)
		if decErr != nil {
			unread[group] = true
			fix := o.fixForGroupName(group)
			o.recordProblem(key, codeAddressGroupUnreadable, decErr, fix)
			logger().Warn("address-group: stored pointer could not be decoded",
				"group", group, "key", key, "error", decErr,
				"code", codeAddressGroupUnreadable, "fix", fix)
			continue
		}
		if ptr.Group != group {
			unread[group] = true
			fix := o.fixForGroupName(group)
			errMismatch := errors.New("pointer group name disagrees with key")
			o.recordProblem(key, codeAddressGroupUnreadable, errMismatch, fix)
			logger().Warn("address-group: stored pointer group disagrees with key",
				"group", group, "pointer-group", ptr.Group,
				"code", codeAddressGroupUnreadable, "fix", fix)
			continue
		}
		o.clearProblem(key, codeAddressGroupUnreadable)
		o.pointers[group] = ptr
		if ptr.Removed {
			continue
		}
		o.readDataset(ctx, group, &ptr)
	}
	return unread, true
}

func (o *owner) readDataset(ctx context.Context, group string, ptr *policygroup.Pointer) {
	key := ptr.DatasetKey()
	if key == "" {
		return
	}
	fix := o.fixForGroupName(group)
	raw, found, err := o.state.StateGet(ctx, key)
	if err != nil {
		o.recordProblem(key, codeAddressGroupUnreadable, err, fix)
		logger().Warn("address-group: stored dataset could not be read",
			"group", group, "key", key, "error", err,
			"code", codeAddressGroupUnreadable, "fix", fix)
		return
	}
	if !found {
		missingErr := policygroup.ErrDatasetNotPointed
		o.recordProblem(key, codeAddressGroupUnreadable, missingErr, fix)
		logger().Warn("address-group: stored dataset named by pointer is missing",
			"group", group, "key", key, "error", missingErr,
			"code", codeAddressGroupUnreadable, "fix", fix)
		return
	}
	ds, decErr := policygroup.DecodeDataset(key, raw)
	if decErr != nil {
		o.recordProblem(key, codeAddressGroupUnreadable, decErr, fix)
		logger().Warn("address-group: stored dataset failed verification",
			"group", group, "key", key, "error", decErr,
			"code", codeAddressGroupUnreadable, "fix", fix)
		return
	}
	o.clearProblem(key, codeAddressGroupUnreadable)
	o.datasets[group] = ds
}

// backfillCountryPointerDigests completes older stored country pointers that
// predate per-registry SubSourceDigests using the five stored RIR manifests
// (A-6, AC-28). It populates SubSourceDigests only when all five manifests
// exist and no manifest was fetched after the pointer's ValidatedAt, then
// persists the pointer at a raised generation and emits the usual notice so
// the firewall re-reads and enforces the list.
func (o *owner) backfillCountryPointerDigests(ctx context.Context) {
	if o.state == nil {
		return
	}
	tokens := irr.RegistryTokens()
	digests := make(map[string]string, len(tokens))
	fetchedAt := make(map[string]time.Time, len(tokens))
	for _, reg := range tokens {
		st := o.rir.regState(reg)
		if !st.hasData {
			return
		}
		if st.ambiguous {
			return
		}
		if st.corrupt {
			return
		}
		if st.manifest.Source == "" {
			return
		}
		if st.manifest.FetchedAt.IsZero() {
			return
		}
		digests[reg] = st.manifest.Source
		fetchedAt[reg] = st.manifest.FetchedAt
	}

	cgroups := o.cfg.countryGroups()
	for i := range cgroups {
		g := cgroups[i]
		ptr, hasPtr := o.pointers[g.Name]
		if !hasPtr {
			continue
		}
		if ptr.Removed {
			continue
		}
		if len(ptr.SubSourceDigests) > 0 {
			continue
		}
		if ptr.Source.Kind != sourceKindCountry {
			continue
		}
		if ptr.ValidatedAt.IsZero() {
			continue
		}
		newerFile := false
		for _, reg := range tokens {
			if fetchedAt[reg].After(ptr.ValidatedAt) {
				newerFile = true
				break
			}
		}
		if newerFile {
			continue
		}
		gen, err := o.state.StateIncrement(ctx, policygroup.GenerationKey())
		if err != nil {
			logger().Warn("address-group: failed to increment generation while backfilling country pointer digests",
				"group", g.Name, "error", err, "code", codeAddressGroupUnsaved, "fix", o.fixForGroup(g))
			continue
		}
		updated := ptr
		updated.Generation = gen
		updated.SubSourceDigests = make(map[string]string, len(digests))
		maps.Copy(updated.SubSourceDigests, digests)
		encoded, encErr := policygroup.EncodePointer(&updated)
		if encErr != nil {
			continue
		}
		if putErr := o.state.StatePut(ctx, policygroup.PointerKey(g.Name), encoded); putErr != nil {
			logger().Warn("address-group: failed to persist backfilled country pointer digests",
				"group", g.Name, "error", putErr, "code", codeAddressGroupUnsaved, "fix", o.fixForGroup(g))
			continue
		}
		o.pointers[g.Name] = updated
		o.emitNotice(ctx, policygroup.DatasetNotice{
			Group:      g.Name,
			Generation: gen,
			Digest:     updated.Digest,
			Removed:    false,
		})
	}
}

// logCountryGroupsAtStart emits the config-plugin-verify error with the exact
// set system rir delegation-source fix lines for any country group whose RIR
// sources are not all written, and logs an informational line when a stored
// country list stays in use without all of its sources named.
func (o *owner) logCountryGroupsAtStart() {
	if !o.cfg.hasMissingRIRSources() {
		return
	}
	fix := missingRegistriesFix(o.cfg.rirSources)
	cgroups := o.cfg.countryGroups()
	for i := range cgroups {
		g := cgroups[i]
		refusal := missingRegistriesError(g.Name, o.cfg.rirSources)
		logger().Error(refusal.Error(),
			"group", g.Name,
			"code", diagnostic.CodeConfigPluginVerify,
			"fix", fix)
		if ptr, hasPtr := o.pointers[g.Name]; hasPtr &&
			policygroup.PointerMatchesSource(g.Name, &ptr, g.Source, policygroup.MatchModeStart) {
			logger().Info("address-group: keeping stored country list in use while the configuration does not name where it came from",
				"group", g.Name,
				"fetched-at", ptr.FetchedAt.UTC().Format(time.RFC3339))
		}
	}
}

func (o *owner) fixForGroup(g groupConfig) string {
	if g.Source.Kind == sourceKindCountry && o.cfg.hasMissingRIRSources() {
		return missingRegistriesFix(o.cfg.rirSources)
	}
	return updateFix(g.Name)
}

func (o *owner) fixForGroupName(name string) string {
	if g, ok := o.cfg.groupByName(name); ok {
		return o.fixForGroup(g)
	}
	return updateFix(name)
}

func (o *owner) removeUnpointed(ctx context.Context, unread map[string]bool) {
	if o.state == nil {
		return
	}
	keys, err := o.state.StateList(ctx, policygroup.DatasetPrefix)
	if err != nil {
		o.recordProblem(policygroup.DatasetPrefix, codeAddressGroupUnreadable, err, cmdShowAddressGroup)
		logger().Warn("address-group: failed to list stored datasets for cleanup",
			"error", err, "code", codeAddressGroupUnreadable, "fix", cmdShowAddressGroup)
		return
	}
	for _, key := range keys {
		if group, ok := policygroup.DatasetKeyGroup(key); ok {
			if unread[group] {
				continue
			}
			if ptr, pointed := o.pointers[group]; pointed && !ptr.Removed && ptr.DatasetKey() == key {
				continue
			}
		}
		if rmErr := o.state.StateRemove(ctx, key); rmErr != nil {
			logger().Warn("address-group: orphan stored dataset could not be removed",
				"key", key, "error", rmErr, "code", codeAddressGroupUnsaved, "fix", cmdShowAddressGroup)
			continue
		}
	}
}

// publishDataset implements Step 9 of the spec:
//   - If raw members and source identity are unchanged relative to the active
//     stored dataset, it updates pointer metadata only without raising
//     generation or emitting a notice.
//   - Otherwise, it writes the raw dataset first, increments generation, writes
//     the pointer carrying that generation, emits address-group:dataset-stored,
//     deletes any replaced dataset with a different key, and appends a bounded
//     change-log entry.
func (o *owner) publishDataset(
	ctx context.Context,
	g groupConfig,
	ipv4, ipv6 []netip.Prefix,
	rawFamilies uint8,
	meta publishMeta,
	now time.Time,
) (changed bool, err error) {
	if o.state == nil {
		return false, errors.New("address-group: state store is unavailable")
	}

	prevPtr, hadPtr := o.pointers[g.Name]
	prevDS, hadDS := o.datasets[g.Name]
	sameActiveSource := hadPtr && policygroup.PointerMatchesSource(g.Name, &prevPtr, g.Source, policygroup.MatchModeStrict) && hadDS

	var subDigests map[string]string
	if g.Source.Kind == sourceKindCountry {
		subDigests = rirSourceDigests(o.cfg.rirSources)
	}

	if sameActiveSource && sameRawMembership(prevDS, ipv4, ipv6, rawFamilies) {
		// Unchanged raw members from the same source identity: update pointer
		// validation time, validators, and outcome only. Do NOT raise
		// generation and do NOT emit a notice.
		updatedPtr := prevPtr
		updatedPtr.ValidatedAt = now.UTC().Truncate(time.Second)
		updatedPtr.StaleSince = time.Time{}
		updatedPtr.ETag = meta.etag
		updatedPtr.LastModified = meta.lastModified
		updatedPtr.UnparsedLines = meta.unparsedLines
		updatedPtr.FirstBadLine = meta.firstBadLine
		updatedPtr.LastOutcome = meta.outcome
		updatedPtr.LastError = ""
		if subDigests != nil {
			updatedPtr.SubSourceDigests = subDigests
		}
		encoded, encErr := policygroup.EncodePointer(&updatedPtr)
		if encErr != nil {
			return false, encErr
		}
		if putErr := o.state.StatePut(ctx, policygroup.PointerKey(g.Name), encoded); putErr != nil {
			o.recordProblem(g.Name, codeAddressGroupUnsaved, putErr, updateFix(g.Name))
			logger().Warn("address-group: failed to update validation metadata on pointer",
				"group", g.Name, "error", putErr, "code", codeAddressGroupUnsaved, "fix", updateFix(g.Name))
			return false, putErr
		}
		o.pointers[g.Name] = updatedPtr
		o.clearProblem(g.Name, codeAddressGroupUnsaved)
		o.clearProblem(g.Name, codeAddressGroupFetchFailed)
		o.clearProblem(g.Name, codeAddressGroupOversize)
		return false, nil
	}

	// Build raw (uninverted) Dataset.
	ds, err := policygroup.NewDataset(policygroup.DatasetInput{
		Group:       g.Name,
		SourceKind:  g.Source.Kind,
		SourceKey:   g.Source.CanonicalKey(),
		RawFamilies: rawFamilies,
		IPv4:        ipv4,
		IPv6:        ipv6,
		FetchedAt:   now,
		ValidatedAt: now,
	})
	if err != nil {
		o.recordProblem(g.Name, codeAddressGroupOversize, err, clearFix(g.Name))
		logger().Warn("address-group: dataset failed validation before store",
			"group", g.Name, "error", err, "code", codeAddressGroupOversize, "fix", clearFix(g.Name))
		return false, err
	}

	value := make([]byte, ds.EncodedLen())
	ds.WriteTo(value, 0)
	digestBytes := policygroup.DatasetDigest(value)
	digestHex := hex.EncodeToString(digestBytes[:])
	dataKey := zefs.KeyAddressGroupDataset.Key(g.Name, digestHex)
	sharesKey := hadPtr && !prevPtr.Removed && prevPtr.DatasetKey() == dataKey

	// 1. Write raw dataset first so no pointer ever references missing bytes.
	if err := o.state.StatePut(ctx, dataKey, value); err != nil {
		o.recordProblem(g.Name, codeAddressGroupUnsaved, err, updateFix(g.Name))
		logger().Warn("address-group: failed to store dataset",
			"group", g.Name, "key", dataKey, "error", err,
			"code", codeAddressGroupUnsaved, "fix", updateFix(g.Name))
		return false, err
	}

	// 2. Increment monotonic generation counter.
	gen, err := o.state.StateIncrement(ctx, policygroup.GenerationKey())
	if err != nil {
		o.removeTornDataset(ctx, g.Name, dataKey, sharesKey)
		o.recordProblem(g.Name, codeAddressGroupUnsaved, err, updateFix(g.Name))
		logger().Warn("address-group: failed to increment generation counter",
			"group", g.Name, "error", err, "code", codeAddressGroupUnsaved, "fix", updateFix(g.Name))
		return false, err
	}

	// 3. Write pointer carrying the new generation and digest.
	ptr := policygroup.Pointer{
		Group:            g.Name,
		Source:           g.Source,
		SubSourceDigests: subDigests,
		Digest:           digestHex,
		Generation:       gen,
		Removed:          false,
		ETag:             meta.etag,
		LastModified:     meta.lastModified,
		FetchedAt:        now.UTC().Truncate(time.Second),
		ValidatedAt:      now.UTC().Truncate(time.Second),
		UnparsedLines:    meta.unparsedLines,
		FirstBadLine:     meta.firstBadLine,
		LastOutcome:      meta.outcome,
	}
	encodedPtr, err := policygroup.EncodePointer(&ptr)
	if err != nil {
		o.removeTornDataset(ctx, g.Name, dataKey, sharesKey)
		return false, err
	}
	if err := o.state.StatePut(ctx, policygroup.PointerKey(g.Name), encodedPtr); err != nil {
		o.removeTornDataset(ctx, g.Name, dataKey, sharesKey)
		o.recordProblem(g.Name, codeAddressGroupUnsaved, err, updateFix(g.Name))
		logger().Warn("address-group: failed to store pointer",
			"group", g.Name, "error", err, "code", codeAddressGroupUnsaved, "fix", updateFix(g.Name))
		return false, err
	}

	o.pointers[g.Name] = ptr
	o.datasets[g.Name] = ds
	o.clearProblem(g.Name, codeAddressGroupUnsaved)
	o.clearProblem(g.Name, codeAddressGroupFetchFailed)
	o.clearProblem(g.Name, codeAddressGroupOversize)
	o.clearProblem(policygroup.PointerKey(g.Name), codeAddressGroupUnreadable)
	o.clearProblem(dataKey, codeAddressGroupUnreadable)
	if hadPtr && prevPtr.DatasetKey() != "" {
		o.clearProblem(prevPtr.DatasetKey(), codeAddressGroupUnreadable)
	}

	// 4. Emit address-group:dataset-stored notice.
	o.emitNotice(ctx, policygroup.DatasetNotice{
		Group:      g.Name,
		Generation: gen,
		Digest:     digestHex,
		Removed:    false,
	})

	// 5. Delete replaced dataset only if its key differs from the new key.
	if hadPtr && !prevPtr.Removed && !sharesKey && prevPtr.DatasetKey() != "" {
		if rmErr := o.state.StateRemove(ctx, prevPtr.DatasetKey()); rmErr != nil {
			logger().Warn("address-group: failed to remove replaced dataset; next start will clean it up",
				"group", g.Name, "key", prevPtr.DatasetKey(), "error", rmErr,
				"code", codeAddressGroupUnsaved, "fix", updateFix(g.Name))
		}
	}

	// 6. Append bounded change-log record into statestore.
	changeName := meta.changeName
	if changeName == "" && g.Source.Kind == sourceKindURL {
		changeName = g.URL
	}
	_ = o.history.append(ctx, g.Name, changeRecord{ //nolint:errcheck // historyStore logs and raises doctor warnings on error.
		Time:      now.UTC().Truncate(time.Second),
		Group:     g.Name,
		Source:    g.Source.Kind,
		Name:      changeName,
		Family:    meta.changeFamily,
		Status:    meta.changeStatus,
		Old:       meta.changeOld,
		New:       meta.changeNew,
		IPv4Count: len(ipv4),
		IPv6Count: len(ipv6),
		Digest:    digestHex,
	})

	setGroupMembersMetric(g.Name, len(ipv4), len(ipv6))
	setGroupDataAgeMetric(g.Name, 0)
	return true, nil
}

// updatePointerMetadata refreshes pointer metadata on a matching 304 Not
// Modified response without changing dataset, generation, or emitting a notice.
func (o *owner) updatePointerMetadata(ctx context.Context, g groupConfig, etag, lastMod, outcome string, now time.Time) error {
	ptr, ok := o.pointers[g.Name]
	if !ok {
		return policygroup.ErrNotStored
	}
	if ptr.Removed {
		return policygroup.ErrNotStored
	}
	ptr.ValidatedAt = now.UTC().Truncate(time.Second)
	ptr.StaleSince = time.Time{}
	if etag != "" {
		ptr.ETag = etag
	}
	if lastMod != "" {
		ptr.LastModified = lastMod
	}
	ptr.LastOutcome = outcome
	ptr.LastError = ""
	encoded, err := policygroup.EncodePointer(&ptr)
	if err != nil {
		return err
	}
	if o.state != nil {
		if err := o.state.StatePut(ctx, policygroup.PointerKey(g.Name), encoded); err != nil {
			o.recordProblem(g.Name, codeAddressGroupUnsaved, err, updateFix(g.Name))
			logger().Warn("address-group: failed to save 304 validation metadata",
				"group", g.Name, "error", err, "code", codeAddressGroupUnsaved, "fix", updateFix(g.Name))
			return err
		}
	}
	o.pointers[g.Name] = ptr
	o.clearProblem(g.Name, codeAddressGroupUnsaved)
	o.clearProblem(g.Name, codeAddressGroupFetchFailed)
	o.clearProblem(g.Name, codeAddressGroupOversize)
	setGroupDataAgeMetric(g.Name, 0)
	return nil
}

// recordURLFailure records a failed URL refresh without altering the stored
// dataset or raising generation. If an active pointer exists for the same
// source, its StaleSince (once), LastOutcome, and LastError are persisted.
func (o *owner) recordURLFailure(ctx context.Context, g groupConfig, outcome string, fetchErr error, now time.Time) {
	code := codeAddressGroupFetchFailed
	fix := o.fixForGroup(g)
	if outcome == outcomeFailedOversize {
		code = codeAddressGroupOversize
		fix = clearFix(g.Name)
	}
	o.recordProblem(g.Name, code, fetchErr, fix)
	o.lastStatus[g.Name] = groupRuntimeStatus{
		lastOutcome: outcome,
		lastError:   fetchErr.Error(),
		staleSince:  o.staleSinceOrNow(g.Name, now),
	}
	msg := "address-group: URL refresh failed, keeping last good dataset"
	if g.Source.Kind == sourceKindCountry {
		msg = "address-group: country dataset build failed, keeping last good dataset"
	}
	if outcome == outcomeFailedOversize {
		logger().Warn(msg,
			"group", g.Name, "source", g.Source.Kind, "url", g.URL, "outcome", outcome, "error", fetchErr,
			"code", codeAddressGroupOversize, "fix", fix)
	} else {
		logger().Warn(msg,
			"group", g.Name, "source", g.Source.Kind, "url", g.URL, "outcome", outcome, "error", fetchErr,
			"code", codeAddressGroupFetchFailed, "fix", fix)
	}

	ptr, ok := o.pointers[g.Name]
	if !ok {
		return
	}
	if !policygroup.PointerMatchesSource(g.Name, &ptr, g.Source, policygroup.MatchModeStrict) {
		return
	}
	if ptr.StaleSince.IsZero() {
		ptr.StaleSince = now.UTC().Truncate(time.Second)
	}
	ptr.LastOutcome = outcome
	ptr.LastError = fetchErr.Error()
	encoded, encErr := policygroup.EncodePointer(&ptr)
	if encErr != nil {
		return
	}
	if o.state != nil {
		if putErr := o.state.StatePut(ctx, policygroup.PointerKey(g.Name), encoded); putErr != nil {
			logger().Warn("address-group: failed to persist failure metadata on pointer",
				"group", g.Name, "error", putErr, "code", codeAddressGroupUnsaved, "fix", updateFix(g.Name))
			return
		}
	}
	o.pointers[g.Name] = ptr
}

func (o *owner) staleSinceOrNow(group string, now time.Time) time.Time {
	if ptr, ok := o.pointers[group]; ok && !ptr.Removed && !ptr.StaleSince.IsZero() {
		return ptr.StaleSince
	}
	if st, ok := o.lastStatus[group]; ok && !st.staleSince.IsZero() {
		return st.staleSince
	}
	return now.UTC().Truncate(time.Second)
}

// writeClearTombstone atomically removes stored members for g and records a
// durable Removed pointer at a raised generation, pauses polling, and emits
// the removal notice. If g already holds a tombstone (retry of a failed clear
// barrier), it re-emits against the tombstone's generation without losing it.
func (o *owner) writeClearTombstone(ctx context.Context, g groupConfig) (generation uint32, alreadyTombstoned bool, err error) {
	if o.state == nil {
		return 0, false, errors.New("address-group: state store is unavailable")
	}
	prevPtr, hadPtr := o.pointers[g.Name]
	if hadPtr && prevPtr.Removed {
		o.sched.pauseGroup(g.Name)
		o.emitNotice(ctx, policygroup.DatasetNotice{
			Group:      g.Name,
			Generation: prevPtr.Generation,
			Removed:    true,
		})
		return prevPtr.Generation, true, nil
	}

	gen, err := o.state.StateIncrement(ctx, policygroup.GenerationKey())
	if err != nil {
		o.recordProblem(g.Name, codeAddressGroupUnsaved, err, clearFix(g.Name))
		logger().Warn("address-group: clear failed to increment generation",
			"group", g.Name, "error", err, "code", codeAddressGroupUnsaved, "fix", clearFix(g.Name))
		return 0, false, err
	}

	tombstoneSource := g.Source
	if g.Source.IsPartial() {
		if hadPtr && !prevPtr.Removed {
			tombstoneSource = prevPtr.Source
		} else {
			tombstoneSource = policygroup.SourceIdentity{
				Kind: g.Source.Kind,
				Key:  g.Source.Partial.BaseKey,
			}
		}
	}
	tombstone := policygroup.Pointer{
		Group:       g.Name,
		Source:      tombstoneSource,
		Generation:  gen,
		Removed:     true,
		LastOutcome: "cleared",
	}
	encoded, err := policygroup.EncodePointer(&tombstone)
	if err != nil {
		return 0, false, err
	}
	if err := o.state.StatePut(ctx, policygroup.PointerKey(g.Name), encoded); err != nil {
		o.recordProblem(g.Name, codeAddressGroupUnsaved, err, clearFix(g.Name))
		logger().Warn("address-group: clear failed to write durable tombstone pointer",
			"group", g.Name, "error", err, "code", codeAddressGroupUnsaved, "fix", clearFix(g.Name))
		return 0, false, err
	}

	if hadPtr && !prevPtr.Removed && prevPtr.DatasetKey() != "" {
		if rmErr := o.state.StateRemove(ctx, prevPtr.DatasetKey()); rmErr != nil {
			logger().Warn("address-group: clear could not remove dataset bytes; tombstone stands",
				"group", g.Name, "key", prevPtr.DatasetKey(), "error", rmErr,
				"code", codeAddressGroupUnsaved, "fix", clearFix(g.Name))
		}
	}
	if g.Source.Kind == sourceKindDNS {
		if purgeErr := o.dns.purge(ctx, g.Name, g.DNSNames); purgeErr != nil {
			logger().Warn("address-group: clear could not remove all DNS answers; tombstone stands",
				"group", g.Name, "error", purgeErr,
				"code", codeAddressGroupUnsaved, "fix", clearFix(g.Name))
		}
	}

	o.pointers[g.Name] = tombstone
	delete(o.datasets, g.Name)
	delete(o.lastStatus, g.Name)
	o.sched.pauseGroup(g.Name)
	if g.Source.Kind == sourceKindCountry {
		o.rearmSchedule()
	}
	o.clearGroupProblems(g.Name)
	setGroupMembersMetric(g.Name, 0, 0)
	setGroupDataAgeMetric(g.Name, 0)

	o.emitNotice(ctx, policygroup.DatasetNotice{
		Group:      g.Name,
		Generation: gen,
		Removed:    true,
	})
	return gen, false, nil
}

func (o *owner) removeTornDataset(ctx context.Context, group, key string, sharesKey bool) {
	if sharesKey {
		return
	}
	if err := o.state.StateRemove(ctx, key); err != nil {
		logger().Warn("address-group: unpublished dataset could not be removed; next start cleans it up",
			"group", group, "key", key, "error", err,
			"code", codeAddressGroupUnsaved, "fix", updateFix(group))
	}
}

func (o *owner) emitNotice(ctx context.Context, notice policygroup.DatasetNotice) {
	if o.notices == nil {
		return
	}
	payload, err := policygroup.EncodeDatasetNotice(notice)
	if err == nil {
		_, err = o.notices.EmitEvent(ctx, policygroup.NoticeNamespace, policygroup.EventDatasetStored, "", "", payload)
	}
	if err != nil {
		o.recordProblem(notice.Group, codeAddressGroupUnsaved, err, updateFix(notice.Group))
		logger().Warn("address-group: consumers were not notified of dataset change; generation gap will recover",
			"group", notice.Group, "generation", notice.Generation, "error", err,
			"code", codeAddressGroupUnsaved, "fix", updateFix(notice.Group))
	}
}

func sameRawMembership(ds policygroup.Dataset, ipv4, ipv6 []netip.Prefix, rawFamilies uint8) bool {
	if ds.RawFamilies() != rawFamilies {
		return false
	}
	if !slices.Equal(ds.IPv4(), ipv4) {
		return false
	}
	return slices.Equal(ds.IPv6(), ipv6)
}

// daemonStateReader reads stored datasets directly from the daemon's statestore
// under the address-group owner's read grant, used by policygroup.Resolve for
// non-firewall callers inside the daemon.
type daemonStateReader struct{}

func (daemonStateReader) StateGet(_ context.Context, key string) ([]byte, bool, error) {
	if !statestore.PluginKeyReadable(policygroup.OwnerPlugin, key) {
		var tb textbuf.Buffer
		return nil, false, errors.New(tb.Str("address-group: key ").Str(key).Str(" is not readable").String())
	}
	return statestore.Read(key)
}

// resolveStoredSource is the policygroup.Resolver registered for "url", "dns",
// and "country" member sources. It returns raw (uninverted) prefixes from the
// daemon's stored dataset, or an error when the store is absent or holds no
// active copy matching the configured source identity.
func resolveStoredSource(name string, group map[string]any) ([]netip.Prefix, error) {
	var extraSections map[string]map[string]any
	if tree := runningDaemonConfigTree(); tree != nil {
		if sysMap, ok := tree[configRootSystem].(map[string]any); ok {
			if rirMap, hasRIR := sysMap["rir"].(map[string]any); hasRIR {
				extraSections = map[string]map[string]any{configPathSystemRIR: rirMap}
			}
		}
	}
	id, sourced, err := policygroup.SourceIdentityFromNodeWithSections(name, group, extraSections)
	if err != nil {
		return nil, err
	}
	if !sourced {
		return nil, policygroup.ErrNotStored
	}
	stored, err := policygroup.ReadGroupMode(context.Background(), daemonStateReader{}, name, id, policygroup.MatchModeStart)
	if err != nil {
		return nil, err
	}
	v4 := stored.Dataset.IPv4()
	v6 := stored.Dataset.IPv6()
	out := make([]netip.Prefix, 0, len(v4)+len(v6))
	out = append(out, v4...)
	out = append(out, v6...)
	return out, nil
}
