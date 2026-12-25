// Design: docs/architecture/address-group-owner.md -- live configuration restore fencing and adoption
// Related: restore_inputs.go -- rebases restored pointers onto destination generation
// Related: owner.go -- single worker goroutine fenced during live restore

package addressgroup

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/component/resolve/irr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/zefs"
)

var errRestoreHoldingAddressGroup = errors.New("address-group: configuration restore holds publication")

type ownerRestore struct {
	id         string
	cfg        ownerConfig
	applying   bool
	savedSets  map[string]policygroup.StoredDataset
	savedDNS   map[dnsNameKey]resolvedName
	savedRIR   map[string]rirManifest
	tombstones map[string]policygroup.Pointer
}

func (r *ownerRestore) matches(id string) bool {
	if r == nil {
		return false
	}
	return r.id == id
}

func (o *owner) registerRestore(p *sdk.Plugin, cfgTx *sdk.ConfigTx[ownerConfig]) {
	var preparedID string
	var preparedSections []rpc.ConfigSection
	transaction.RegisterFilterRestoreOwner(p, transaction.FilterRestoreOwner{
		Prepare: func(ctx context.Context, id string, sections []rpc.ConfigSection, read transaction.FilterRestoreReader) error {
			cfg, err := parseOwnerConfig(sections)
			if err != nil {
				return err
			}
			prepared, err := readRestoreScope(ctx, read, func(ctx context.Context, page int) ([]byte, bool, error) {
				return p.StateGet(ctx, zefs.FilterRestoreKeysPage(id, page))
			})
			if err != nil {
				return err
			}
			prepared.id = id
			prepared.cfg = cfg
			if cfg.hasCountryGroups() {
				if !cfg.allRIRSourcesUsable() {
					return missingRegistriesError(cfg.firstCountryGroupName(), cfg.rirSources)
				}
				for _, reg := range irr.RegistryTokens() {
					manifest, ok := prepared.savedRIR[reg]
					if !ok {
						var tb textbuf.Buffer
						return errors.New(tb.Str("address-group: restore is missing RIR manifest for ").Str(reg).String())
					}
					if manifest.Source != cfg.rirSources[reg].sourceDigest() {
						var tb textbuf.Buffer
						return errors.New(tb.Str("address-group: restored RIR manifest for ").Str(reg).Str(" disagrees with restored delegation source").String())
					}
				}
			}

			o.mu.Lock()
			defer o.mu.Unlock()
			if err := ctx.Err(); err != nil {
				return err
			}
			if o.restore != nil && o.restore.applying {
				return errRestoreHoldingAddressGroup
			}
			if len(sections) == 0 {
				sections = []rpc.ConfigSection{{Root: policy.RootName, Data: "{}"}}
			}
			o.restore = prepared
			preparedID = id
			preparedSections = sections
			return nil
		},
		Apply: o.fenceRestore,
		Rollback: func(_ context.Context, _ string) error {
			return nil
		},
		Complete: func(ctx context.Context, input rpc.ConfigCompleteInput) error {
			if preparedID == input.TransactionID && input.Accepted {
				if err := cfgTx.Configure(preparedSections); err != nil {
					return err
				}
			}
			if err := o.completeRestore(ctx, input.TransactionID, input.Accepted); err != nil {
				return err
			}
			if preparedID == input.TransactionID {
				preparedID = ""
				preparedSections = nil
			}
			return nil
		},
	})
}

func readRestoreScope(
	ctx context.Context,
	read transaction.FilterRestoreReader,
	keysPage func(context.Context, int) ([]byte, bool, error),
) (*ownerRestore, error) {
	prepared := &ownerRestore{
		savedSets:  make(map[string]policygroup.StoredDataset),
		savedDNS:   make(map[dnsNameKey]resolvedName),
		savedRIR:   make(map[string]rirManifest),
		tombstones: make(map[string]policygroup.Pointer),
	}
	for page := 0; ; page++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		data, found, err := keysPage(ctx, page)
		if err != nil {
			return nil, err
		}
		if !found {
			break
		}
		var keys []string
		if err := json.Unmarshal(data, &keys); err != nil {
			return nil, err
		}
		for _, key := range keys {
			if err := prepared.readCapturedKey(ctx, key, read); err != nil {
				return nil, err
			}
		}
	}
	return prepared, nil
}

func (r *ownerRestore) readCapturedKey(ctx context.Context, key string, read transaction.FilterRestoreReader) error {
	if group, found := strings.CutPrefix(key, policygroup.PointerPrefix); found {
		ptr, err := policygroup.ReadPointerRaw(ctx, read, group)
		if err != nil {
			return err
		}
		if ptr.Removed {
			r.tombstones[group] = ptr
			return nil
		}
		stored, err := policygroup.ReadDataset(ctx, read, group, &ptr)
		if err != nil {
			return err
		}
		r.savedSets[group] = stored
		return nil
	}
	if rest, found := strings.CutPrefix(key, policygroup.DNSAnswerPrefix); found {
		unit, ok := parseDNSAnswerKeySuffix(rest)
		if !ok {
			var tb textbuf.Buffer
			return errors.New(tb.Str("address-group: invalid restored DNS answer key ").Quoted(key).String())
		}
		raw, exists, err := read.StateGet(ctx, key)
		if err != nil {
			return err
		}
		if !exists {
			return policygroup.ErrNotStored
		}
		answer, err := decodeSavedAnswer(raw, unit.family)
		if err != nil {
			return err
		}
		r.savedDNS[unit] = answer
		return nil
	}
	if reg, found := strings.CutPrefix(key, zefs.AddressGroupRIRManifestPrefix); found {
		raw, exists, err := read.StateGet(ctx, key)
		if err != nil {
			return err
		}
		if !exists {
			return policygroup.ErrNotStored
		}
		manifest, err := decodeRIRManifest(reg, raw)
		if err != nil {
			return err
		}
		rawFile, err := reassembleRIRChunks(manifest, func(chunkKey string) ([]byte, bool, error) {
			return read.StateGet(ctx, chunkKey)
		})
		if err != nil {
			return err
		}
		if _, err := parseRIRDelegatedFile(reg, rawFile); err != nil {
			return err
		}
		r.savedRIR[reg] = manifest
	}
	return nil
}

func parseDNSAnswerKeySuffix(rest string) (dnsNameKey, bool) {
	group, afterGroup, ok := strings.Cut(rest, "/")
	if !ok {
		return dnsNameKey{}, false
	}
	if group == "" {
		return dnsNameKey{}, false
	}
	name, famLabel, ok := strings.Cut(afterGroup, "/")
	if !ok {
		return dnsNameKey{}, false
	}
	if name == "" {
		return dnsNameKey{}, false
	}
	if strings.Contains(famLabel, "/") {
		return dnsNameKey{}, false
	}
	switch famLabel {
	case familyV4.label:
		return dnsNameKey{group: group, name: name, family: familyV4}, true
	case familyV6.label:
		return dnsNameKey{group: group, name: name, family: familyV6}, true
	default:
		return dnsNameKey{}, false
	}
}

func (o *owner) restoreHeld() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.restoreHeldLocked()
}

func (o *owner) restoreHeldLocked() bool {
	if o.privateStart {
		return true
	}
	if o.restore != nil && o.restore.applying {
		return true
	}
	return false
}

func (o *owner) fenceRestore(ctx context.Context, id string) error {
	o.mu.Lock()
	if err := ctx.Err(); err != nil {
		o.mu.Unlock()
		return err
	}
	if !o.restore.matches(id) {
		o.mu.Unlock()
		return errors.New("address-group: configuration restore has no prepared publisher")
	}
	if !o.restore.applying {
		o.restore.applying = true
	}
	o.mu.Unlock()

	o.cancelAllInFlight()
	o.poke()

	return o.request(ctx, ownerRequest{
		cutover: true,
		run: func(runCtx context.Context) commandAnswer {
			return commandAnswer{err: runCtx.Err()}
		},
	}).err
}

func (o *owner) completeRestore(ctx context.Context, id string, accepted bool) error {
	o.mu.Lock()
	prepared := o.restore
	if !prepared.matches(id) {
		o.mu.Unlock()
		return nil
	}
	if accepted && !prepared.applying {
		o.mu.Unlock()
		return errors.New("address-group: accepted restore has no publisher hold")
	}
	o.mu.Unlock()

	return o.request(ctx, ownerRequest{
		cutover: true,
		run: func(runCtx context.Context) commandAnswer {
			if err := runCtx.Err(); err != nil {
				return commandAnswer{err: err}
			}
			o.mu.Lock()
			current := o.restore == prepared
			o.mu.Unlock()
			if !current {
				return commandAnswer{}
			}
			if accepted {
				if err := o.adoptRestoredState(runCtx, prepared); err != nil {
					return commandAnswer{err: err}
				}
			}
			o.mu.Lock()
			if o.restore == prepared {
				o.restore = nil
				if accepted {
					o.privateStart = false
					o.pendingConfig = nil
				}
			}
			o.mu.Unlock()
			o.poke()
			return commandAnswer{}
		},
	}).err
}

// adoptRestoredState reads the rebased pointers from the live store, adopts
// restored datasets and DNS answers, and rearms the refresh schedule.
func (o *owner) adoptRestoredState(ctx context.Context, prepared *ownerRestore) error {
	selected := make(map[string]policygroup.Pointer, len(prepared.savedSets))
	for _, name := range slices.Sorted(maps.Keys(prepared.savedSets)) {
		ptr, err := policygroup.ReadPointer(ctx, o.state, name)
		if err != nil {
			var tb textbuf.Buffer
			return errors.New(tb.Str("address-group: read rebased pointer for ").Str(name).Str(": ").Err(err).String())
		}
		saved := prepared.savedSets[name].Pointer
		if ptr.DatasetKey() != saved.DatasetKey() {
			var tb textbuf.Buffer
			return errors.New(tb.Str("address-group: rebased pointer for ").Str(name).Str(" selects a different dataset").String())
		}
		selected[name] = ptr
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	prevGroups := o.cfg.groupNames()
	o.cfg = prepared.cfg
	o.mu.Lock()
	o.snapshotCfg = prepared.cfg
	o.mu.Unlock()

	o.pointers = make(map[string]policygroup.Pointer, len(selected)+len(prepared.tombstones))
	o.datasets = make(map[string]policygroup.Dataset, len(selected))
	o.lastStatus = make(map[string]groupRuntimeStatus)
	for _, name := range prevGroups {
		o.sched.resumeGroup(name)
		o.sched.dropGroup(name)
		o.clearGroupProblems(name)
	}
	for i := range prepared.cfg.groups {
		name := prepared.cfg.groups[i].Name
		o.sched.resumeGroup(name)
		o.sched.dropGroup(name)
		o.clearGroupProblems(name)
	}

	for name := range selected {
		ds := prepared.savedSets[name].Dataset
		o.pointers[name] = selected[name]
		o.datasets[name] = ds
	}
	for name := range prepared.tombstones {
		o.pointers[name] = prepared.tombstones[name]
		o.sched.pauseGroup(name)
	}

	o.dns.open(ctx, o.cfg.groups)
	if o.cfg.hasCountryGroups() {
		o.rir.loadAll(ctx)
	} else {
		o.rir.gcUnusedAll(ctx)
	}
	o.rearmSchedule()
	o.publishView(ctx)
	return nil
}
