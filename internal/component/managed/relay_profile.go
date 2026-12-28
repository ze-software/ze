// Design: docs/architecture/fleet-config.md -- the relay-profile leaf of a hub client block
// Design: docs/architecture/doctor-and-health-checks.md -- the relay-profile doctor check
// Related: register.go -- registers the closed leaf, the config validator and the doctor check
// Related: register_doctor_codes.go -- codeDoctorManagedRelayProfileInvalid

package managed

import (
	"context"
	"log/slog"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/fleet"
)

// leafRelayProfile is the leaf of a `bus hub client` block that names the
// authorization profile the hub's commands run under on this device.
//
// The leaf declares no ze:reference and no leafref, on purpose. A reference that
// fails beneath a client block makes a start drop the whole block, and with it
// the connection to the hub. A name under the authz-profile source also puts
// command authorization in use for the users who log in to this device. The leaf
// is judged here instead, with the names that source answers.
const leafRelayProfile = "relay-profile"

// relayProfileDoctorCheck reports a relay-profile leaf that names no profile.
// Registered from register.go. It reads the parsed configuration, because the
// strict load the post-config checks wait for refuses that leaf.
var relayProfileDoctorCheck = diagnostic.DoctorCheck{
	Name:         "relay-profile",
	Phase:        diagnostic.DoctorPhaseParsedConfig,
	Order:        729,
	Component:    doctorComponent,
	Dependencies: []string{doctorNeedsConfigTree},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{codeDoctorManagedRelayProfileInvalid},
	Check:        checkRelayProfile,
}

// relayProfileRefusal is one relay-profile leaf that names no usable profile.
type relayProfileRefusal struct {
	leafPath string // the config path of the leaf, such as bus/hub/client[edge-01]/relay-profile
	refusal  *opererr.Error
}

// relayProfileRefusals judges the relay-profile leaf of every hub client block
// of tree, in the order they are written. A block without the leaf grants
// nothing and is never refused. tree MUST hold no deactivated node.
func relayProfileRefusals(tree *config.Tree) []relayProfileRefusal {
	if tree == nil {
		return nil
	}
	hub := tree.GetContainerPath("bus/hub")
	if hub == nil {
		return nil
	}
	var names []string // read once, for the first leaf found
	var refusals []relayProfileRefusal
	for _, entry := range hub.GetListOrdered("client") {
		profile, written := entry.Value.Get(leafRelayProfile)
		if !written {
			continue
		}
		if names == nil {
			names = authz.ProfileNames(tree.ToPluginMap())
		}
		refusal := judgeRelayProfile(hub.ListEntryKey("client", entry.Key), profile, names)
		if refusal == nil {
			continue
		}
		var path textbuf.Buffer
		refusals = append(refusals, relayProfileRefusal{
			leafPath: path.Str("bus/hub/client[").Str(entry.Key).Str("]/").Str(leafRelayProfile).String(),
			refusal:  refusal,
		})
	}
	return refusals
}

// judgeRelayProfile answers why the hub client block named client may not name
// profile, or nil when profile is one of names. The value is quoted in every
// text: a reserved name starts with a byte no terminal prints.
func judgeRelayProfile(client, profile string, names []string) *opererr.Error {
	leaf := "bus hub client " + configtext.QuoteCommandWord(client)
	fix := "set " + leaf + " " + leafRelayProfile + " " + authz.ReadOnlyProfile
	usable := make([]string, 0, len(names))
	for _, name := range names {
		if fleet.ValidRelayProfileName(name) {
			usable = append(usable, name)
		}
	}
	available := "the hub can run no command on this device until the leaf names one of: " + strings.Join(usable, ", ")
	if profile == "" {
		return opererr.New(leaf+": "+leafRelayProfile+" is empty", available, fix)
	}
	if aaa.IsReservedName(profile) {
		return opererr.New(leaf+": "+leafRelayProfile+" "+strconv.Quote(profile)+" is a name Ze reserves for itself", available, fix)
	}
	// A name the device cannot state to its hub (fleet.RelayAdvertisement) would
	// grant commands while the hub shows no grant.
	stated := "the device states this name to its hub, so rename the profile to use it; " + available
	if len(profile) > fleet.RelayProfileNameMax {
		return opererr.New(leaf+": "+leafRelayProfile+" names a profile of "+strconv.Itoa(len(profile))+
			" bytes, and a name has at most "+strconv.Itoa(fleet.RelayProfileNameMax)+" bytes", stated, fix)
	}
	if !fleet.ValidRelayProfileName(profile) {
		return opererr.New(leaf+": "+leafRelayProfile+" "+strconv.Quote(profile)+" holds a character that does not print", stated, fix)
	}
	if slices.Contains(names, profile) {
		return nil
	}
	return opererr.New(leaf+": "+leafRelayProfile+" "+strconv.Quote(profile)+" is not an authorization profile", available, fix)
}

// validateRelayProfiles is the config validator of the leaf. Validation, commit
// and reload refuse the config on a failure. A start keeps the leaf and the
// client block, because register.go registers the leaf as a closed block.
func validateRelayProfiles(tree *config.Tree) []config.TreeFailure {
	refusals := relayProfileRefusals(tree)
	failures := make([]config.TreeFailure, 0, len(refusals))
	for _, refused := range refusals {
		failures = append(failures, config.TreeFailure{
			BlockPath: refused.leafPath,
			Err:       &config.CodedError{Code: codeDoctorManagedRelayProfileInvalid, Err: refused.refusal},
		})
	}
	return failures
}

// relayProfileHubFix is the fix of a refused leaf on a device that follows a
// hub. The hub's copy is named by the first client block of tree, the one the
// device connects with, which is not always the block refused holds.
func relayProfileHubFix(tree *config.Tree, refused relayProfileRefusal) string {
	var connected string
	if hub := tree.GetContainerPath("bus/hub"); hub != nil {
		if clients := hub.GetListOrdered("client"); len(clients) > 0 {
			connected = clients[0].Key
		}
	}
	return fixOnHub(connected, refused.refusal.Fix())
}

// followsHub reports whether store says that the device is managed. A flag that
// cannot be read answers false, and the fix then names the local commit: the
// store check reports the unreadable store.
func followsHub(store storage.Storage) bool {
	if store == nil {
		return false
	}
	managed, err := ManagedFlag(store)
	// refuse-by-default: guards relayProfileDoctorCheck -- the finding stands either way; the store check reports the unreadable flag
	if err != nil {
		return false
	}
	return managed
}

// checkRelayProfile is the doctor check of the leaf. The tree of the context
// holds no deactivated node: the parse that builds it removes them
// (config.ParseTreeForValidation).
func checkRelayProfile(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	// refuse-by-default: guards relayProfileDoctorCheck -- a context holding a non-*Tree is rejected by the doctor runner
	if !ok {
		return nil
	}
	// refuse-by-default: guards relayProfileDoctorCheck -- no configuration to judge
	if tree == nil {
		return nil
	}
	refusals := relayProfileRefusals(tree)
	if len(refusals) == 0 {
		return nil
	}
	managed := followsHub(ctx.Store)
	diags := make([]diagnostic.Diagnostic, 0, len(refusals))
	for _, refused := range refusals {
		fix := refused.refusal.Fix() + ", then commit"
		if managed {
			fix = relayProfileHubFix(tree, refused)
		}
		diags = append(diags, diagnostic.Diagnostic{
			Code:     codeDoctorManagedRelayProfileInvalid,
			Severity: diagnostic.SeverityError,
			Message:  refused.refusal.Problem(),
			Help:     refused.refusal.Why(),
			Fix:      fix,
		})
	}
	return diags
}

// ReportRelayProfile logs, as an error, each relay-profile leaf of the
// configuration a managed device starts with that names no usable profile. The
// start goes on: the device keeps its hub connection and the hub can run no
// command on it. Only a managed start calls this, so the fix is always the one
// made on the hub. tree MUST be the tree the start runs, which holds no
// deactivated node.
func ReportRelayProfile(tree *config.Tree) {
	for _, refused := range relayProfileRefusals(tree) {
		report := opererr.New(refused.refusal.Problem(), refused.refusal.Why(), relayProfileHubFix(tree, refused))
		logger().LogAttrs(context.Background(), slog.LevelError, report.Problem(),
			report.LogAttrs(slog.String("code", codeDoctorManagedRelayProfileInvalid))...)
	}
}
