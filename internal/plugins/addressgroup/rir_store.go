// Design: docs/architecture/address-group-owner.md -- chunked RIR state persistence, ambiguous-write recovery, and bounded GC
// Related: rir_parse.go -- parses reassembled RIR files and coalesces merged country prefixes
// Related: rir_fetch.go -- downloads or imports raw RIR files
// Related: owner.go -- schedules per-RIR refreshes and rebuilds country address groups

package addressgroup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/resolve/irr"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/zefs"
)

const (
	rirChunkSize            = zefs.AddressGroupRIRChunkValueMax
	rirMaxChunks            = 256
	rirManifestMaxBytes     = zefs.AddressGroupRIRManifestValueMax
	rirMaxGenerationsOnDisk = 2
)

// rirChunkBytes is a package var so unit tests can exercise multi-chunk storage
// and GC with smaller payloads. Production code never mutates it.
var rirChunkBytes = rirChunkSize

var (
	errRIRManifestMalformed = errors.New("address-group: RIR manifest is malformed")
	errRIRChunkMissing      = errors.New("address-group: RIR chunk referenced by manifest is missing")
	errRIRDigestMismatch    = errors.New("address-group: reassembled RIR chunks do not match manifest digest")
	errRIRGCBlocked         = errors.New("address-group: RIR chunk garbage collection is blocked with 2 generations on disk")
)

// rirManifest is the JSON metadata stored at meta/address-group/rir-current/{registry}.
type rirManifest struct {
	Registry    string    `json:"registry"`
	Source      string    `json:"source"`
	Location    string    `json:"location"`
	Digest      string    `json:"digest"`
	ByteLength  int       `json:"byte-length"`
	ChunkCount  int       `json:"chunk-count"`
	FileDate    string    `json:"file-date"`
	Serial      string    `json:"serial"`
	RecordCount int       `json:"record-count"`
	FetchedAt   time.Time `json:"fetched-at"`
}

func encodeRIRManifest(m rirManifest) ([]byte, error) {
	if err := validateRIRManifest(m.Registry, m); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	if len(raw) > rirManifestMaxBytes {
		return nil, errors.Join(errRIRManifestMalformed, errors.New("RIR manifest exceeds 16 KiB bound"))
	}
	return raw, nil
}

func decodeRIRManifest(expectedRegistry string, raw []byte) (rirManifest, error) {
	if len(raw) == 0 {
		return rirManifest{}, errors.Join(errRIRManifestMalformed, errors.New("empty RIR manifest"))
	}
	if len(raw) > rirManifestMaxBytes {
		return rirManifest{}, errors.Join(errRIRManifestMalformed, errors.New("RIR manifest exceeds 16 KiB bound"))
	}
	var m rirManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return rirManifest{}, errors.Join(errRIRManifestMalformed, err)
	}
	if err := validateRIRManifest(expectedRegistry, m); err != nil {
		return rirManifest{}, err
	}
	return m, nil
}

func validateRIRManifest(expectedRegistry string, m rirManifest) error {
	if m.Registry == "" {
		return errors.Join(errRIRManifestMalformed, errors.New("RIR manifest missing registry"))
	}
	if expectedRegistry != "" && m.Registry != expectedRegistry {
		return errors.Join(errRIRManifestMalformed, errors.New("RIR manifest registry disagrees with key"))
	}
	if !slices.Contains(irr.RegistryTokens(), m.Registry) {
		return errors.Join(errRIRManifestMalformed, errors.New("RIR manifest names unknown registry"))
	}
	if m.Source == "" {
		return errors.Join(errRIRManifestMalformed, errors.New("RIR manifest missing source"))
	}
	if !isHexSHA256(m.Digest) {
		return errors.Join(errRIRManifestMalformed, errors.New("RIR manifest digest is not a 64-hex SHA-256"))
	}
	if m.ByteLength <= 0 {
		return errors.Join(errRIRManifestMalformed, errors.New("RIR manifest byte-length must be positive"))
	}
	if m.ByteLength > rirMaxFileBytes {
		return errors.Join(errRIRManifestMalformed, errors.New("RIR manifest byte-length exceeds 64 MiB"))
	}
	if m.ChunkCount < 1 {
		return errors.Join(errRIRManifestMalformed, errors.New("RIR manifest chunk-count must be >= 1"))
	}
	if m.ChunkCount > rirMaxChunks {
		return errors.Join(errRIRManifestMalformed, errors.New("RIR manifest chunk-count exceeds 256"))
	}
	if m.FetchedAt.IsZero() {
		return errors.Join(errRIRManifestMalformed, errors.New("RIR manifest missing fetched-at timestamp"))
	}
	return nil
}

func isHexSHA256(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if c >= '0' && c <= '9' {
			continue
		}
		if c >= 'a' && c <= 'f' {
			continue
		}
		return false
	}
	return true
}

func rirChunkPrefixForRegistry(registry string) string {
	return zefs.AddressGroupRIRChunkPrefix + registry + "/"
}

func parseRIRChunkKey(registry, key string) (digest string, idx int, ok bool) {
	rest, found := strings.CutPrefix(key, rirChunkPrefixForRegistry(registry))
	if !found {
		return "", 0, false
	}
	d, idxStr, hasSlash := strings.Cut(rest, "/")
	if !hasSlash {
		return "", 0, false
	}
	if strings.Contains(idxStr, "/") {
		return "", 0, false
	}
	if !isHexSHA256(d) {
		return "", 0, false
	}
	n, err := strconv.Atoi(idxStr)
	if err != nil {
		return "", 0, false
	}
	if n < 0 {
		return "", 0, false
	}
	if n >= rirMaxChunks {
		return "", 0, false
	}
	return d, n, true
}

// rirRegState holds the worker-owned runtime and persistence state for one RIR.
type rirRegState struct {
	manifest  rirManifest
	hasData   bool
	parsed    *parsedRIRFile
	ambiguous bool
	corrupt   bool
	pinned    map[string]struct{}
	lastError string
	lastCode  string
	lastErrAt time.Time
}

// rirStore owns persisted chunked RIR delegated-extended files, ambiguous-write
// recovery, per-registry bounded GC, and country prefix merging.
// NOT safe for concurrent use: touched exclusively on the owner worker goroutine.
type rirStore struct {
	state  stateIO
	issues issueReporter
	regs   map[string]*rirRegState
	raised map[string]string // registry -> raised report-bus code
}

func newRIRStore(state stateIO, issues issueReporter) *rirStore {
	tokens := irr.RegistryTokens()
	regs := make(map[string]*rirRegState, len(tokens))
	for _, token := range tokens {
		regs[token] = &rirRegState{}
	}
	return &rirStore{
		state:  state,
		issues: issues,
		regs:   regs,
		raised: make(map[string]string),
	}
}

func (s *rirStore) regState(reg string) *rirRegState {
	st, ok := s.regs[reg]
	if !ok {
		st = &rirRegState{}
		s.regs[reg] = st
	}
	return st
}

// loadAll reconciles all five RIR manifests and chunk sets from persistent
// state on startup or after live restore.
func (s *rirStore) loadAll(ctx context.Context) {
	if s.state == nil {
		return
	}
	for _, reg := range irr.RegistryTokens() {
		_ = s.reconcileRegistry(ctx, reg) //nolint:errcheck // reconcileRegistry records per-RIR corrupt/error state for doctor and retry
	}
}

// reconcileRegistry reads back meta/address-group/rir-current/{reg} and its
// referenced chunks via StateGet, verifies byte length, SHA-256, and RIR file
// syntax, clears ambiguous write pins once resolved, and runs per-registry GC.
func (s *rirStore) reconcileRegistry(ctx context.Context, reg string) error {
	if s.state == nil {
		return errors.New("address-group: state store is unavailable")
	}
	st := s.regState(reg)
	manifestKey := zefs.KeyAddressGroupRIRManifest.Key(reg)

	rawManifest, found, readErr := s.state.StateGet(ctx, manifestKey)
	if readErr != nil {
		st.corrupt = true
		st.lastError = readErr.Error()
		st.lastCode = codeAddressGroupUnreadable
		logger().Warn("address-group: stored RIR manifest could not be read; keeping publication suspended",
			"registry", reg, "key", manifestKey, "error", readErr,
			"code", codeAddressGroupUnreadable, "fix", cmdShowAddressGroup)
		return readErr
	}
	if !found {
		st.manifest = rirManifest{}
		st.parsed = nil
		st.hasData = false
		st.ambiguous = false
		st.corrupt = false
		st.pinned = nil
		st.lastError = ""
		st.lastCode = ""
		_, _ = s.gcRegistryChunks(ctx, reg) //nolint:errcheck // best-effort orphan chunk cleanup
		return nil
	}

	manifest, decErr := decodeRIRManifest(reg, rawManifest)
	if decErr != nil {
		st.corrupt = true
		st.ambiguous = false
		st.pinned = nil
		st.lastError = decErr.Error()
		st.lastCode = codeAddressGroupUnreadable
		logger().Warn("address-group: stored RIR manifest is corrupt; keeping publication and GC suspended",
			"registry", reg, "key", manifestKey, "error", decErr,
			"code", codeAddressGroupUnreadable, "fix", cmdShowAddressGroup)
		return decErr
	}

	rawFile, chunkErr := s.readReassembledChunks(ctx, manifest)
	if chunkErr != nil {
		if errors.Is(chunkErr, errRIRChunkMissing) || errors.Is(chunkErr, errRIRDigestMismatch) {
			st.corrupt = true
			st.ambiguous = false
			st.pinned = nil
		}
		st.lastError = chunkErr.Error()
		st.lastCode = codeAddressGroupUnreadable
		logger().Warn("address-group: stored RIR chunks failed verification; keeping publication and GC suspended",
			"registry", reg, "digest", manifest.Digest, "error", chunkErr,
			"code", codeAddressGroupUnreadable, "fix", cmdShowAddressGroup)
		return chunkErr
	}

	parsed, parseErr := parseRIRDelegatedFile(reg, rawFile)
	if parseErr != nil {
		st.corrupt = true
		st.ambiguous = false
		st.pinned = nil
		st.lastError = parseErr.Error()
		st.lastCode = codeAddressGroupUnreadable
		logger().Warn("address-group: stored RIR file failed parse; keeping publication and GC suspended",
			"registry", reg, "digest", manifest.Digest, "error", parseErr,
			"code", codeAddressGroupUnreadable, "fix", cmdShowAddressGroup)
		return parseErr
	}

	st.manifest = manifest
	st.parsed = parsed
	st.hasData = true
	st.ambiguous = false
	st.corrupt = false
	st.pinned = nil
	st.lastError = ""
	st.lastCode = ""
	st.lastErrAt = time.Time{}

	_, _ = s.gcRegistryChunks(ctx, reg) //nolint:errcheck // best-effort cleanup of superseded generation chunks
	return nil
}

func (s *rirStore) readReassembledChunks(ctx context.Context, manifest rirManifest) ([]byte, error) {
	return reassembleRIRChunks(manifest, func(key string) ([]byte, bool, error) {
		return s.state.StateGet(ctx, key)
	})
}

func reassembleRIRChunks(manifest rirManifest, get func(key string) ([]byte, bool, error)) ([]byte, error) {
	buf := make([]byte, 0, manifest.ByteLength)
	for i := range manifest.ChunkCount {
		key := zefs.KeyAddressGroupRIRChunk.Key(manifest.Registry, manifest.Digest, strconv.Itoa(i))
		chunk, found, err := get(key)
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, errRIRChunkMissing
		}
		if len(buf)+len(chunk) > manifest.ByteLength {
			return nil, errRIRDigestMismatch
		}
		buf = append(buf, chunk...)
	}
	if len(buf) != manifest.ByteLength {
		return nil, errRIRDigestMismatch
	}
	sum := sha256.Sum256(buf)
	if hex.EncodeToString(sum[:]) != manifest.Digest {
		return nil, errRIRDigestMismatch
	}
	return buf, nil
}

// gcRegistryChunks lists ONLY this single registry's chunk prefix (never the
// global meta/address-group/rir/ prefix) and deletes every chunk whose digest
// is neither active nor pinned. Returns the set of distinct digests remaining
// on disk for reg.
func (s *rirStore) gcRegistryChunks(ctx context.Context, reg string) (map[string]struct{}, error) {
	if s.state == nil {
		return nil, errors.New("address-group: state store is unavailable")
	}
	st := s.regState(reg)
	prefix := rirChunkPrefixForRegistry(reg)
	keys, err := s.state.StateList(ctx, prefix)
	if err != nil {
		return nil, err
	}

	remaining := make(map[string]struct{})
	var firstErr error
	for _, key := range keys {
		digest, _, valid := parseRIRChunkKey(reg, key)
		keep := false
		if valid {
			if st.hasData && digest == st.manifest.Digest {
				keep = true
			}
			if _, pinned := st.pinned[digest]; pinned {
				keep = true
			}
		}
		if keep {
			remaining[digest] = struct{}{}
			continue
		}
		if rmErr := s.state.StateRemove(ctx, key); rmErr != nil {
			if firstErr == nil {
				firstErr = rmErr
			}
			if valid {
				remaining[digest] = struct{}{}
			}
			logger().Warn("address-group: failed to remove unreferenced RIR chunk",
				"registry", reg, "key", key, "error", rmErr,
				"code", codeAddressGroupUnsaved, "fix", cmdShowAddressGroup)
		}
	}
	return remaining, firstErr
}

// storeFile writes content-addressed chunks 0..count-1 first, confirms every
// chunk StatePut, then swaps meta/address-group/rir-current/{reg}.
//
// Enforces the <= 2 generations per-registry bound before staging new chunks.
// If the manifest StatePut returns an error, both the previous and candidate
// digests are pinned in memory and derived publication for reg is suspended
// until readback reconciliation on the next cycle or startup resolves it.
func (s *rirStore) storeFile(ctx context.Context, reg string, spec rirSourceSpec, raw []byte, parsed *parsedRIRFile, now time.Time) error {
	if s.state == nil {
		return errors.New("address-group: state store is unavailable")
	}
	st := s.regState(reg)

	if st.ambiguous {
		if recErr := s.reconcileRegistry(ctx, reg); recErr != nil {
			return recErr
		}
	}

	chunkSize := rirChunkBytes
	if chunkSize <= 0 || chunkSize > rirChunkSize {
		chunkSize = rirChunkSize
	}
	chunkCount := (len(raw) + chunkSize - 1) / chunkSize
	if chunkCount < 1 {
		return errors.Join(errRIRMalformed, errors.New("empty RIR file"))
	}
	if chunkCount > rirMaxChunks {
		return errRIRTooLarge
	}

	sum := sha256.Sum256(raw)
	digestHex := hex.EncodeToString(sum[:])

	candManifest := rirManifest{
		Registry:    reg,
		Source:      spec.sourceDigest(),
		Location:    spec.redactedLocation(),
		Digest:      digestHex,
		ByteLength:  len(raw),
		ChunkCount:  chunkCount,
		FileDate:    parsed.FileDate,
		Serial:      parsed.Serial,
		RecordCount: parsed.RecordCount,
		FetchedAt:   now.UTC().Truncate(time.Second),
	}
	encodedManifest, encErr := encodeRIRManifest(candManifest)
	if encErr != nil {
		return encErr
	}

	remaining, gcErr := s.gcRegistryChunks(ctx, reg)
	if gcErr != nil {
		st.lastError = gcErr.Error()
		st.lastCode = codeAddressGroupUnsaved
		st.lastErrAt = now
		return gcErr
	}
	_, alreadyOnDisk := remaining[digestHex]
	if !alreadyOnDisk && len(remaining) >= rirMaxGenerationsOnDisk {
		st.lastError = errRIRGCBlocked.Error()
		st.lastCode = codeAddressGroupUnsaved
		st.lastErrAt = now
		logger().Warn("address-group: refusing to stage a third RIR chunk generation while 2 generations remain pinned on disk",
			"registry", reg, "generations", len(remaining),
			"code", codeAddressGroupUnsaved, "fix", cmdShowAddressGroup)
		return errRIRGCBlocked
	}

	prevDigest := ""
	if st.hasData {
		prevDigest = st.manifest.Digest
	}

	// 1. Write and confirm every chunk 0..chunkCount-1 BEFORE writing the manifest.
	var writtenKeys []string
	for i := range chunkCount {
		start := i * chunkSize
		end := min(start+chunkSize, len(raw))
		chunkKey := zefs.KeyAddressGroupRIRChunk.Key(reg, digestHex, strconv.Itoa(i))
		if putErr := s.state.StatePut(ctx, chunkKey, raw[start:end]); putErr != nil {
			// Definite chunk write failure: previous manifest remains active.
			if digestHex != prevDigest {
				if _, pinned := st.pinned[digestHex]; !pinned {
					for _, k := range writtenKeys {
						_ = s.state.StateRemove(ctx, k) //nolint:errcheck // best-effort cleanup after failed chunk put
					}
				}
			}
			st.lastError = putErr.Error()
			st.lastCode = codeAddressGroupUnsaved
			st.lastErrAt = now
			logger().Warn("address-group: failed to persist RIR chunk; keeping previous manifest active",
				"registry", reg, "chunk", i, "error", putErr,
				"code", codeAddressGroupUnsaved, "fix", cmdShowAddressGroup)
			return putErr
		}
		writtenKeys = append(writtenKeys, chunkKey)
	}

	// 2. Swap manifest after all chunks are confirmed durable.
	manifestKey := zefs.KeyAddressGroupRIRManifest.Key(reg)
	if putErr := s.state.StatePut(ctx, manifestKey, encodedManifest); putErr != nil {
		// Ambiguous manifest write (may have committed pre- or post-transport error):
		// pin BOTH previous and candidate digests so GC collects neither until
		// StateGet readback reconciliation resolves which manifest is durable.
		if st.pinned == nil {
			st.pinned = make(map[string]struct{}, 2)
		}
		if prevDigest != "" {
			st.pinned[prevDigest] = struct{}{}
		}
		st.pinned[digestHex] = struct{}{}
		st.ambiguous = true
		st.lastError = putErr.Error()
		st.lastCode = codeAddressGroupUnsaved
		st.lastErrAt = now
		logger().Warn("address-group: RIR manifest write returned an ambiguous error; pinning both generations until readback reconciliation",
			"registry", reg, "previous-digest", prevDigest, "candidate-digest", digestHex, "error", putErr,
			"code", codeAddressGroupUnsaved, "fix", cmdShowAddressGroup)
		return putErr
	}

	st.manifest = candManifest
	st.parsed = parsed
	st.hasData = true
	st.ambiguous = false
	st.corrupt = false
	st.pinned = nil
	st.lastError = ""
	st.lastCode = ""
	st.lastErrAt = time.Time{}

	// 3. Collect superseded chunks now that the new manifest is confirmed.
	_, _ = s.gcRegistryChunks(ctx, reg) //nolint:errcheck // next cycle or startup will collect if removal fails
	return nil
}

// recordFetchFailure records a fetch/checksum/parse error for reg while keeping
// any last-good parsed data intact.
func (s *rirStore) recordFetchFailure(reg, code string, err error, now time.Time) {
	st := s.regState(reg)
	st.lastError = err.Error()
	st.lastCode = code
	st.lastErrAt = now
}

// gcUnusedAll removes all stored RIR manifests and per-registry chunks when no
// country address group remains in the running configuration (AC-11).
func (s *rirStore) gcUnusedAll(ctx context.Context) {
	for _, reg := range irr.RegistryTokens() {
		st := s.regState(reg)
		st.manifest = rirManifest{}
		st.parsed = nil
		st.hasData = false
		st.ambiguous = false
		st.corrupt = false
		st.pinned = nil
		st.lastError = ""
		st.lastCode = ""
		st.lastErrAt = time.Time{}

		if s.state != nil {
			if rmErr := s.state.StateRemove(ctx, zefs.KeyAddressGroupRIRManifest.Key(reg)); rmErr != nil {
				logger().Warn("address-group: failed to remove unused RIR manifest",
					"registry", reg, "error", rmErr, "code", codeAddressGroupUnsaved, "fix", cmdShowAddressGroup)
			}
			_, _ = s.gcRegistryChunks(ctx, reg) //nolint:errcheck // best-effort GC of unused RIR chunks
		}
		s.clearReportIssue(reg)
	}
}

// allReady reports whether all five registries hold valid, non-ambiguous,
// non-corrupt parsed data matching their configured source locations.
func (s *rirStore) allReady(sources map[string]rirSourceSpec) bool {
	for _, reg := range irr.RegistryTokens() {
		spec, ok := sources[reg]
		if !ok {
			return false
		}
		if !s.registryReady(reg, spec) {
			return false
		}
	}
	return true
}

func (s *rirStore) registryReady(reg string, spec rirSourceSpec) bool {
	if !spec.usable() {
		return false
	}
	st := s.regState(reg)
	if !st.hasData {
		return false
	}
	if st.ambiguous {
		return false
	}
	if st.corrupt {
		return false
	}
	if st.parsed == nil {
		return false
	}
	return st.manifest.Source == spec.sourceDigest()
}

// registryNeedsRefresh reports whether reg should be fetched during an explicit
// update of a country group that currently has no active dataset (for example
// after clear): true if missing, ambiguous, corrupt, source-mismatched, or past
// its refresh interval. Valid, fresh stored RIR inputs are reused directly.
func (s *rirStore) registryNeedsRefresh(reg string, spec rirSourceSpec, refreshInterval time.Duration, now time.Time) bool {
	if !s.registryReady(reg, spec) {
		return true
	}
	st := s.regState(reg)
	if st.manifest.FetchedAt.IsZero() {
		return true
	}
	return !st.manifest.FetchedAt.Add(refreshInterval).After(now)
}

// nextDueFromStore returns when reg's stored RIR copy is next due for refresh.
func (s *rirStore) nextDueFromStore(reg string, spec rirSourceSpec, refreshInterval time.Duration) (time.Time, bool) {
	if !s.registryReady(reg, spec) {
		return time.Time{}, false
	}
	st := s.regState(reg)
	if st.manifest.FetchedAt.IsZero() {
		return time.Time{}, false
	}
	return st.manifest.FetchedAt.Add(refreshInterval), true
}

// mergeCountries unions all IPv4 and IPv6 prefixes registered to countries
// across all five registries and coalesces adjacent/overlapping intervals.
func (s *rirStore) mergeCountries(countries []string) (v4, v6 []netip.Prefix) {
	var rawV4 []netip.Prefix
	var rawV6 []netip.Prefix
	for _, reg := range irr.RegistryTokens() {
		st := s.regState(reg)
		if st.parsed == nil {
			continue
		}
		for _, cc := range countries {
			entry, ok := st.parsed.ByCountry[cc]
			if !ok {
				continue
			}
			rawV4 = append(rawV4, entry.IPv4...)
			rawV6 = append(rawV6, entry.IPv6...)
		}
	}
	return coalescePrefixes(rawV4), coalescePrefixes(rawV6)
}

// showRows returns the five per-registry status rows in deterministic token
// order for `show policy address-group` (AC-12).
func (s *rirStore) showRows(sources map[string]rirSourceSpec) []showRIRRow {
	tokens := irr.RegistryTokens()
	rows := make([]showRIRRow, 0, len(tokens))
	for _, reg := range tokens {
		spec := sources[reg]
		st := s.regState(reg)
		row := showRIRRow{
			Registry:  reg,
			Source:    spec.redactedLocation(),
			LastError: st.lastError,
		}
		if st.hasData {
			if !st.manifest.FetchedAt.IsZero() {
				row.FetchedAt = st.manifest.FetchedAt.UTC().Format(time.RFC3339)
			}
			row.FileDate = st.manifest.FileDate
			row.Records = st.manifest.RecordCount
		}
		rows = append(rows, row)
	}
	return rows
}

// findings builds Stage 1 runtime doctor findings for every RIR that has an
// active refresh, checksum, parse, corruption, or blocked-GC failure (AC-5).
func (s *rirStore) findings(cfg ownerConfig, now time.Time) []sdk.DoctorCheckDiagnostic {
	if !cfg.hasCountryGroups() {
		return nil
	}
	fix := updateFix(cfg.firstCountryGroupName())
	if cfg.hasMissingRIRSources() {
		fix = missingRegistriesFix(cfg.rirSources)
	}
	var out []sdk.DoctorCheckDiagnostic
	for _, reg := range irr.RegistryTokens() {
		st := s.regState(reg)
		if st.lastError == "" && !st.ambiguous && !st.corrupt {
			continue
		}
		code := st.lastCode
		if code == "" {
			code = codeAddressGroupFetchFailed
		}
		spec := cfg.rirSources[reg]
		out = append(out, sdk.DoctorCheckDiagnostic{
			Code:     code,
			Severity: string(diagnostic.SeverityWarning),
			Message:  formatRIRFindingMessage(reg, spec, st, now),
			Fix:      fix,
		})
	}
	return out
}

// syncIssues raises or clears report-bus warnings for all five registries so
// `show warnings` reflects per-RIR failures in both internal and forked modes.
func (s *rirStore) syncIssues(cfg ownerConfig, now time.Time) {
	if s.issues == nil {
		return
	}
	if !cfg.hasCountryGroups() {
		for _, reg := range irr.RegistryTokens() {
			s.clearReportIssue(reg)
		}
		return
	}
	fix := updateFix(cfg.firstCountryGroupName())
	if cfg.hasMissingRIRSources() {
		fix = missingRegistriesFix(cfg.rirSources)
	}
	for _, reg := range irr.RegistryTokens() {
		st := s.regState(reg)
		if st.lastError == "" && !st.ambiguous && !st.corrupt {
			s.clearReportIssue(reg)
			continue
		}
		code := st.lastCode
		if code == "" {
			code = codeAddressGroupFetchFailed
		}
		spec := cfg.rirSources[reg]
		msg := formatRIRFindingMessage(reg, spec, st, now)
		subject := "rir:" + reg
		if prevCode, wasRaised := s.raised[reg]; wasRaised && prevCode != code {
			s.clearReportIssue(reg)
		}
		ctx, cancel := context.WithTimeout(context.Background(), issueReportTimeout)
		err := s.issues.RaiseIssue(ctx, sdk.Issue{
			Severity: rpc.ReportWarning,
			Code:     code,
			Subject:  cutAtRune(subject, rpc.ReportSubjectMax),
			Message:  cutAtRune(msg, rpc.ReportMessageMax),
			Fix:      fix,
		})
		cancel()
		if err == nil {
			s.raised[reg] = code
		}
	}
}

func (s *rirStore) clearReportIssue(reg string) {
	if s.issues == nil {
		delete(s.raised, reg)
		return
	}
	code, wasRaised := s.raised[reg]
	if !wasRaised {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), issueReportTimeout)
	defer cancel()
	_ = s.issues.ClearIssue(ctx, code, cutAtRune("rir:"+reg, rpc.ReportSubjectMax)) //nolint:errcheck // best-effort report-bus clear
	delete(s.raised, reg)
}

func formatRIRFindingMessage(reg string, spec rirSourceSpec, st *rirRegState, now time.Time) string {
	var tb textbuf.Buffer
	tb.Str("address-group RIR ").Str(reg).Str(" (").Str(spec.redactedLocation()).Str("): ")
	switch {
	case st.lastError != "":
		tb.Str(st.lastError)
	case st.ambiguous:
		tb.Str("manifest write status is ambiguous; awaiting readback reconciliation")
	default:
		tb.Str("stored RIR data is unreadable")
	}
	if st.hasData && !st.manifest.FetchedAt.IsZero() {
		ageSec := max(int64(now.Sub(st.manifest.FetchedAt).Seconds()), 0)
		tb.Str("; keeping last good data (age ").Int(ageSec).Str("s, fetched ")
		tb.Str(st.manifest.FetchedAt.UTC().Format(time.RFC3339)).Byte(')')
	} else {
		tb.Str("; no last good data stored")
	}
	return tb.String()
}
