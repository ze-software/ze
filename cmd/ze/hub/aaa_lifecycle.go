// Design: ai/patterns/registration.md -- AAA registry (VFS-like)
// Related: infra_setup.go -- infraSetup installs the bundle on config load
// Related: main.go -- runYANGConfig defers closeAAABundle on exit

package hub

import (
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/api"
	"github.com/ze-software/ze/internal/component/authz"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/infra"
)

// aaaBundle holds the live AAA bundle. acceptedLocalIdentity holds every local
// credential and authorization decision from one accepted configuration
// generation, including the complete REST/gRPC authentication mode.
//
// Reload builds a replacement while every fallible operation runs. Before a
// listener can move, it publishes a fail-closed API staging view that contains
// no candidate material. Final acceptance replaces that view with the complete
// candidate in one atomic store. A request receives the authorizer captured by
// the same state that authenticated it.
type acceptedLocalIdentityState struct {
	users                 []aaa.UserCredential
	authorizer            *authz.Store
	loginSets             map[string][]string
	authzGeneration       uint64
	resolveCandidateUsers func() ([]aaa.UserCredential, error)
	zefsUsers             []authz.UserConfig
	apiToken              string
	apiAuthentication     api.Authentication
}

var (
	aaaBundle               atomic.Pointer[aaa.Bundle]
	aaaBundleBootClaimed    atomic.Bool
	acceptedLocalIdentity   atomic.Pointer[acceptedLocalIdentityState]
	committedLocalIdentity  atomic.Pointer[acceptedLocalIdentityState]
	apiAuthStaged           atomic.Bool
	localIdentityGeneration atomic.Uint64
	localAuthzGeneration    atomic.Uint64
	// beforeStoreAcceptedLocalIdentity is a test-only hook invoked right before
	// acceptedLocalIdentity.Store so tests can verify StandingRight ordering.
	beforeStoreAcceptedLocalIdentity func()
)

// Accounting references live for one entered command, including a streaming
// command. Retirement never waits for a command that may itself be committing
// the reload; its final STOP releases the bundle outside aaaAcceptance.
var aaaAccountingLifetime = struct {
	sync.Mutex
	active map[*aaa.Bundle]*aaaAccountingReferences
}{active: make(map[*aaa.Bundle]*aaaAccountingReferences)}

type aaaAccountingReferences struct {
	commands uint64
	retired  bool
	logger   *slog.Logger
}

// claimAAABundleBoot reserves the daemon's single AAA construction attempt.
// A failed build still owns the boot slot so a later infrastructure hook cannot
// publish candidate backends before the surrounding reload is accepted.
func claimAAABundleBoot() bool {
	return aaaBundleBootClaimed.CompareAndSwap(false, true)
}

// swapAAABundle records that boot construction was attempted, installs its
// result, and closes the previously installed bundle (if any). A nil result
// still claims boot ownership so runtime hook reentry cannot retry the build.
//
// Boot is not the only caller. A config reload rebuilds the bundle from the
// reloaded tree and swaps it here at final acceptance (main_reload.go), because
// a RADIUS or TACACS+ client holds the address, the shared secret and the
// timeout it was CONSTRUCTED with and can re-read none of them. The close of
// the replaced bundle is what retires the previous client: both backends name a
// config reload as the swap their Close expects (internal/component/radius,
// internal/component/tacacs).
func swapAAABundle(b *aaa.Bundle, logger *slog.Logger) {
	closeRetiredAAABundle(installAAABundle(b), logger)
}

// installAAABundle records that boot construction was attempted and installs b
// in the atomic slot. It returns the bundle it retired, and the caller MUST pass
// that bundle to closeRetiredAAABundle: until it is closed, the retired chain
// still holds its RADIUS socket open and its TACACS+ accounting worker running.
func installAAABundle(b *aaa.Bundle) *aaa.Bundle {
	aaaAccountingLifetime.Lock()
	defer aaaAccountingLifetime.Unlock()
	aaaBundleBootClaimed.Store(true)
	prev := aaaBundle.Swap(b)
	if prev == b {
		return nil
	}
	aaa.NotifyLoginChanged()
	return prev
}

// closeRetiredAAABundle retires the bundle installAAABundle replaced. It MUST
// be called after installation, outside aaaAcceptance. Outstanding accounting
// commands keep the bundle until their STOP; otherwise Close drains it now.
// Either way its checks of servers that are down, and their warnings, end now:
// the configuration that named those servers is gone.
func closeRetiredAAABundle(prev *aaa.Bundle, logger *slog.Logger) {
	if prev == nil {
		return
	}
	prev.Retire()
	aaaAccountingLifetime.Lock()
	if refs := aaaAccountingLifetime.active[prev]; refs != nil {
		refs.retired = true
		refs.logger = logger
		aaaAccountingLifetime.Unlock()
		return
	}
	aaaAccountingLifetime.Unlock()
	if err := prev.Close(); err != nil && logger != nil {
		logger.Warn("aaa: previous bundle close error on swap", "error", err)
	}
}

// aaaAcceptance serializes the acceptance tail of a config reload: the accepted
// identity publication, the accounting provider registration and the bundle
// install. A caller MUST hold it across all three, and MUST NOT hold it across
// the retired bundle's Close (closeRetiredAAABundle states the same obligation).
//
// Two reload drivers reach that tail on different goroutines: handleSIGHUPReload
// (main_reload.go) and reloadAfterCommitContext (main.go), which any SSH or web
// session editor calls. The plugin server's transaction lock excludes them only
// across Server.reloadConfig (internal/component/plugin/server/reload.go), which
// releases while every acceptance step is still ahead of both.
var aaaAcceptance sync.Mutex

// aaaAcceptedConfigOrder is the read order of the last accepted reload's
// configuration, and aaaAcceptanceRetired records that shutdown has closed the
// slot for good. Both are guarded by aaaAcceptance.
var (
	aaaAcceptedConfigOrder uint64
	aaaAcceptanceRetired   bool
)

// aaaConfigReadOrder numbers the configurations reloads read, in read order.
var aaaConfigReadOrder atomic.Uint64

// nextAAAConfigReadOrder numbers the configuration one reload has just read.
//
// Read order IS recency order: every reload reads the same store, so a tree read
// later can never describe an older configuration than a tree read earlier. That
// is what the acceptance order alone cannot say. The transaction lock releases
// before the tail, so a reload that read FIRST can still reach the tail LAST,
// and a lock over the tail would then let it install a chain built from the
// configuration the operator has already replaced.
func nextAAAConfigReadOrder() uint64 {
	return aaaConfigReadOrder.Add(1)
}

// acceptReloadedAAA publishes one reload's accepted local identity and installs
// the AAA chain that reload built, as one indivisible acceptance. order is the
// number nextAAAConfigReadOrder gave that reload's configuration.
//
// It returns the bundle the install retired, which the caller MUST pass to
// closeRetiredAAABundle. When installed is false the caller MUST close its own
// candidate instead: a candidate that is not installed still owns an open RADIUS
// socket and a started TACACS+ accounting worker.
func acceptReloadedAAA(identity *acceptedLocalIdentityState, bundle *aaa.Bundle, order uint64) (retired *aaa.Bundle, installed bool) {
	aaaAcceptance.Lock()
	defer aaaAcceptance.Unlock()

	if aaaAcceptanceRetired {
		// closeAAABundle has run, so the daemon is shutting down. Installing
		// here would revive a chain nothing is left to close, and leave its
		// TACACS+ accounting worker running past exit.
		return nil, false
	}
	if order <= aaaAcceptedConfigOrder {
		// A reload that read its configuration LATER has already been accepted,
		// so this one describes a superseded configuration. Neither its identity
		// nor its chain may replace what that reload published.
		return nil, false
	}
	aaaAcceptedConfigOrder = order

	if identity != nil {
		publishAcceptedLocalIdentity(identity)
	}
	if bundle == nil {
		return nil, false
	}
	registerAAAAccountingProvider(bundle)
	return installAAABundle(bundle), true
}

// stageReloadedAAA installs a newly built AAA bundle at the Zone 2 -> 3
// management boundary without closing the replaced bundle yet. The caller
// MUST either retire prior at acceptance (closeRetiredAAABundle) or roll back
// via restoreStagedAAA.
func stageReloadedAAA(bundle *aaa.Bundle) (prior *aaa.Bundle, ok bool) {
	aaaAcceptance.Lock()
	defer aaaAcceptance.Unlock()
	if aaaAcceptanceRetired {
		return nil, false
	}
	if bundle == nil {
		return nil, false
	}
	registerAAAAccountingProvider(bundle)
	return installAAABundle(bundle), true
}

// restoreStagedAAA reverses stageReloadedAAA on rollback, reinstalling prior
// if staged is still active and closing staged outside aaaAcceptance.
func restoreStagedAAA(staged, prior *aaa.Bundle, logger *slog.Logger) {
	if staged == nil {
		return
	}
	aaaAcceptance.Lock()
	if !aaaAcceptanceRetired && aaaBundle.Load() == staged {
		registerAAAAccountingProvider(prior)
		_ = installAAABundle(prior)
	}
	aaaAcceptance.Unlock()
	closeRetiredAAABundle(staged, logger)
}

// finalizeReloadedAAAOrder records acceptance of a reload whose AAA bundle was
// already installed at the Zone 2 -> 3 boundary. Returns false when shutdown
// retired AAA or a newer config order already won.
func finalizeReloadedAAAOrder(identity *acceptedLocalIdentityState, order uint64) bool {
	aaaAcceptance.Lock()
	defer aaaAcceptance.Unlock()
	if aaaAcceptanceRetired {
		return false
	}
	if order <= aaaAcceptedConfigOrder {
		return false
	}
	aaaAcceptedConfigOrder = order
	if identity != nil {
		publishAcceptedLocalIdentity(identity)
	}
	return true
}

// publishLocalIdentity serializes the read-decide-store sequence
// publishAcceptedLocalIdentity runs.
//
// Two reload drivers reach that sequence on different goroutines:
// handleSIGHUPReload (main_reload.go) and the web or SSH commit path through
// reloadAfterCommitContext (main.go). The plugin server's transaction lock
// excludes them only across Server.reloadConfig (plugin/server/reload.go),
// which releases while the reload still has every identity step in front of
// it, so nothing else stops one driver from deciding a generation against a
// state the other is about to replace.
var publishLocalIdentity sync.Mutex

// apiAuthStageToken is a monotonic token guarded by publishLocalIdentity that
// identifies the active stageAPIAuthentication generation. Full identity
// publications (publishAcceptedLocalIdentity) and shutdown (closeAAABundle)
// advance it so an older reload's deferred restore never overwrites a newer
// accepted generation, while Zone 2 -> 3 local-identity staging/restoration
// preserves it so listener rollback cleanly restores the saved API auth.
var apiAuthStageToken uint64

// publishAcceptedLocalIdentity installs one complete accepted identity
// generation. Callers must finish every fallible reload step before publishing
// a candidate.
//
// The generations are decided HERE and not by the caller. Deciding them means
// comparing the candidate against the ACCEPTED credentials, and only an answer
// read at the instant of the store is still true when the store happens. A
// decision taken where the candidate is built let the other driver publish in
// between, and a reused number then revived every session that publication had
// revoked.
func publishAcceptedLocalIdentity(state *acceptedLocalIdentityState) {
	publishLocalIdentity.Lock()
	defer publishLocalIdentity.Unlock()

	stampLocalIdentityGeneration(state)
	aaa.SetAcceptedLocalUsers(state.users)
	loginSets := state.loginSets
	if loginSets == nil {
		loginSets = map[string][]string{}
	}
	aaa.SetAcceptedLoginSets(loginSets)
	apiAuthStageToken++
	apiAuthStaged.Store(false)
	if beforeStoreAcceptedLocalIdentity != nil {
		beforeStoreAcceptedLocalIdentity()
	}
	acceptedLocalIdentity.Store(state)
	committedLocalIdentity.Store(state)
	aaa.NotifyLoginChanged()
}

// stageManagementLocalIdentity activates candidate local AAA users, authz
// store, and login sets at the Zone 2 -> 3 management boundary while keeping
// the prior API authentication state intact until API listener migration
// settles, returning the prior state for rollback via
// restoreManagementLocalIdentity.
func stageManagementLocalIdentity(state *acceptedLocalIdentityState) *acceptedLocalIdentityState {
	publishLocalIdentity.Lock()
	defer publishLocalIdentity.Unlock()

	prior := acceptedLocalIdentity.Load()
	stampLocalIdentityGeneration(state)
	if apiAuthStaged.Load() {
		state.apiAuthentication = api.Authentication{}
	} else if prior != nil {
		state.apiAuthentication = prior.apiAuthentication
	}
	aaa.SetAcceptedLocalUsers(state.users)
	loginSets := state.loginSets
	if loginSets == nil {
		loginSets = map[string][]string{}
	}
	aaa.SetAcceptedLoginSets(loginSets)
	if beforeStoreAcceptedLocalIdentity != nil {
		beforeStoreAcceptedLocalIdentity()
	}
	acceptedLocalIdentity.Store(state)
	aaa.NotifyLoginChanged()
	return prior
}

// restoreManagementLocalIdentity reverts stageManagementLocalIdentity on
// rollback. If API authentication is currently fail-closed staged (for example
// because API listener rollback failed), the fail-closed API gate is preserved.
func restoreManagementLocalIdentity(prior *acceptedLocalIdentityState) {
	if prior == nil {
		return
	}
	publishLocalIdentity.Lock()
	defer publishLocalIdentity.Unlock()

	restored := *prior
	if apiAuthStaged.Load() {
		restored.apiAuthentication = api.Authentication{}
	}
	aaa.SetAcceptedLocalUsers(restored.users)
	loginSets := restored.loginSets
	if loginSets == nil {
		loginSets = map[string][]string{}
	}
	aaa.SetAcceptedLoginSets(loginSets)
	if beforeStoreAcceptedLocalIdentity != nil {
		beforeStoreAcceptedLocalIdentity()
	}
	acceptedLocalIdentity.Store(&restored)
	aaa.NotifyLoginChanged()
}

// stampLocalIdentityGeneration decides the per-user generation
// (UserCredential.UserGeneration) of every credential this identity publishes
// and writes it into the state. The caller MUST hold publishLocalIdentity.
//
// Two grants read it, and both check the live entry of THEIR OWN user:
//   - web.SessionStore.validateToken, for a locally anchored ze-session cookie
//     (internal/component/web/auth.go);
//   - aaa.acceptedGenerationAuthorizer, the break-glass recovery grant a
//     `ze init` bootstrap admin's live session holds
//     (internal/component/aaa/login_profiles.go, AuthorizerForResult), checked
//     against the generations aaa.SetAcceptedLocalUsers publishes.
//
// A user's generation advances only when that user's own record changes, so
// changing one user's password, adding or removing a user or adding another
// user's SSH key revokes nobody else, while a change to the grant user's own
// password hash, profiles, keys or login set, or that user's removal, revokes
// the grant.
//
// A record equal to the accepted one keeps its number. Advancing on every
// reload made an operator's own config commit revoke the session that issued
// it: the commit reloaded, the generation moved, and the same request rendered
// its commit bar read-only and answered every later edit with 403.
func stampLocalIdentityGeneration(state *acceptedLocalIdentityState) {
	accepted := acceptedLocalIdentity.Load()
	records := make(map[string]int, len(state.users))
	for _, user := range state.users {
		records[user.Name]++
	}
	for i := range state.users {
		if records[state.users[i].Name] > 1 {
			// A name the candidate repeats cannot be paired with one accepted
			// record, so its records get fresh numbers: revoking fails closed.
			state.users[i].UserGeneration = localIdentityGeneration.Add(1)
			continue
		}
		state.users[i].UserGeneration = localUserGenerationFor(accepted, state.users[i])
	}
	state.authzGeneration = localAuthzGeneration.Add(1)
	state.apiAuthentication = buildAPIAuthentication(
		state.users,
		state.apiToken,
		acceptedLocalGenerationAuthorizer{
			store:      state.authorizer,
			generation: state.authzGeneration,
		},
	)
}

// localUserGenerationFor returns the accepted per-user generation of user when
// the accepted state holds exactly one record of that name with the same
// credentials, and a fresh number otherwise. Users are paired by NAME, never by
// position, so a reordered user list keeps every number. Every fresh number
// comes from one process-wide counter, so it is never reused and never shared
// by two records: a user removed and added again with the same password does
// not revive a session the removal revoked. A name that appears twice in the
// accepted state gets a fresh number: the pairing is ambiguous, and revoking
// fails closed. The caller MUST hold publishLocalIdentity.
func localUserGenerationFor(accepted *acceptedLocalIdentityState, user aaa.UserCredential) uint64 {
	if accepted != nil {
		var previous aaa.UserCredential
		matches := 0
		for _, candidate := range accepted.users {
			if candidate.Name == user.Name {
				previous = candidate
				matches++
			}
		}
		if matches == 1 {
			if sameLocalCredential(previous, user) {
				return previous.UserGeneration
			}
		}
	}
	return localIdentityGeneration.Add(1)
}

// sameLocalCredential compares the two records of one user. UserGeneration is
// excluded: it is the stamp this comparison decides, so reading it here would
// compare a record against itself.
//
// Every other field of aaa.UserCredential is read. A field added to that struct
// and not added here would stop revoking a live session on a change nobody
// compared, so TestSameLocalCredentialReadsEveryField pins the field count and
// fails the moment the struct grows.
func sameLocalCredential(accepted, candidate aaa.UserCredential) bool {
	return accepted.Name == candidate.Name &&
		accepted.Hash == candidate.Hash &&
		slices.Equal(accepted.Profiles, candidate.Profiles) &&
		slices.Equal(accepted.PublicKeys, candidate.PublicKeys) &&
		accepted.LoginSet == candidate.LoginSet
}

// newAcceptedLocalIdentity builds one candidate identity. The result carries no
// generation and no API authentication mode: publishAcceptedLocalIdentity
// decides and stamps both at the instant it installs the state. A candidate a
// later reload step rejects therefore consumes no generation. The caller MUST
// publish the result before any surface reads it.
func newAcceptedLocalIdentity(users []aaa.UserCredential, store *authz.Store, resolveCandidateUsers func() ([]aaa.UserCredential, error), apiToken string) *acceptedLocalIdentityState {
	return &acceptedLocalIdentityState{
		users:                 append([]aaa.UserCredential(nil), users...),
		authorizer:            store,
		loginSets:             map[string][]string{},
		resolveCandidateUsers: resolveCandidateUsers,
		apiToken:              apiToken,
	}
}

// withLoginSets attaches a cloned copy of the extracted login-service sets to
// this candidate identity before publication. A nil map normalizes to an empty
// non-nil map because an accepted configuration with no login-service section
// has zero defined sets, distinct from the retired nil state closeAAABundle
// publishes.
func (s *acceptedLocalIdentityState) withLoginSets(sets map[string][]string) *acceptedLocalIdentityState {
	cloned := make(map[string][]string, len(sets))
	for name, services := range sets {
		if services == nil {
			cloned[name] = []string{}
			continue
		}
		cloned[name] = slices.Clone(services)
	}
	s.loginSets = cloned
	return s
}

// withZefsUsers records the immutable boot zefs power-user snapshot so
// Zone 2 -> 3 management hooks can resolve candidate local users from a
// candidate config tree before ConfigProvider is mutated. An empty slice is
// normalized to non-nil so callers distinguish a wired empty store from an
// unwired test state.
func (s *acceptedLocalIdentityState) withZefsUsers(users []authz.UserConfig) *acceptedLocalIdentityState {
	if len(users) == 0 {
		s.zefsUsers = []authz.UserConfig{}
		return s
	}
	s.zefsUsers = slices.Clone(users)
	return s
}

func (s *acceptedLocalIdentityState) resolveUsersFromTree(tree map[string]any) ([]aaa.UserCredential, bool) {
	if s == nil {
		return nil, false
	}
	if s.zefsUsers == nil {
		return nil, false
	}
	active := zeconfig.ActiveConfigMap(tree)
	system, _ := active["system"].(map[string]any)
	var current []authz.UserConfig
	if system != nil {
		current = infra.ExtractAuthUsers(system)
	}
	return mergeAuthUsers(s.zefsUsers, current), true
}

// checkAcceptedLocalLoginService checks whether username may authenticate on
// service against the currently accepted local identity generation.
//
// Anonymous principals (empty username, such as MCP none or single-token modes)
// are ungated. Reserved usernames and an absent accepted generation fail closed
// with aaa.ErrAuthRejected. A named principal with no matching local user
// record has no login-service restriction configured and is admitted. When a
// local user record exists, aaa.CheckLoginService enforces its LoginSet while
// preserving the local ReservedRecoveryProfile exemption.
func checkAcceptedLocalLoginService(username, service string) error {
	if username == "" {
		// refuse-by-default: guards mcpServiceDeps -- anonymous MCP modes
		// carry no named account to match against a login-service set.
		return nil
	}
	if aaa.IsReservedName(username) {
		return aaa.ErrAuthRejected
	}
	state := acceptedLocalIdentity.Load()
	if state == nil {
		return aaa.CheckLoginService(username, nil, service)
	}
	for _, u := range state.users {
		if u.Name == username {
			res := aaa.AuthResult{
				Authenticated: true,
				Source:        aaa.SourceLocal,
				Profiles:      u.Profiles,
				LoginSet:      u.LoginSet,
			}
			return aaa.CheckLoginService(username, &res, service)
		}
	}
	// refuse-by-default: guards mcpServiceDeps -- a named principal with no
	// local user record has no login-service set configured and is admitted per
	// OD-3 option (a).
	return nil
}

// liveAcceptedAPIAuthentication returns one immutable accepted API generation.
// A missing state and the explicit staging state both reject every request.
func liveAcceptedAPIAuthentication() api.Authentication {
	state := acceptedLocalIdentity.Load()
	if state == nil {
		return api.Authentication{}
	}
	return state.apiAuthentication
}

// stageAPIAuthentication hides every accepted and candidate API credential
// while listeners migrate. The returned restore is used only when the reload is
// rejected and listener rollback succeeds; successful reload publishes the
// complete candidate instead.
//
// Both staging and restore serialize under publishLocalIdentity and check
// apiAuthStageToken: a concurrent reload that publishes a complete identity (or
// daemon shutdown via closeAAABundle) advances the token so an older restore
// never downgrades the accepted generation, while a Zone 2 -> 3 local-identity
// rollback (restoreManagementLocalIdentity) preserves the token so this restore
// clears apiAuthStaged and puts the saved API credentials back on the restored
// snapshot.
func stageAPIAuthentication() func() {
	publishLocalIdentity.Lock()
	previous := acceptedLocalIdentity.Load()
	if previous == nil {
		publishLocalIdentity.Unlock()
		return func() {}
	}
	savedAPIAuth := previous.apiAuthentication
	staged := *previous
	staged.apiAuthentication = api.Authentication{}
	apiAuthStageToken++
	myToken := apiAuthStageToken
	apiAuthStaged.Store(true)
	acceptedLocalIdentity.Store(&staged)
	publishLocalIdentity.Unlock()

	return func() {
		publishLocalIdentity.Lock()
		defer publishLocalIdentity.Unlock()
		if apiAuthStageToken != myToken {
			return
		}
		apiAuthStaged.Store(false)
		current := acceptedLocalIdentity.Load()
		if current == nil {
			return
		}
		restored := *current
		restored.apiAuthentication = savedAPIAuth
		acceptedLocalIdentity.Store(&restored)
	}
}

// liveAcceptedLocalUsers returns credentials from the accepted generation.
// It never reads ConfigProvider, whose roots hold a reload candidate while the
// transaction is still fallible.
func liveAcceptedLocalUsers() ([]aaa.UserCredential, error) {
	state := acceptedLocalIdentity.Load()
	if state == nil {
		return nil, errNoAcceptedLocalIdentity
	}
	return state.users, nil
}

// closeAAABundle closes the installed bundle and clears the accepted local
// identity. Called via defer from runYANGConfig so backend workers drain and no
// credential or policy state survives daemon shutdown.
func closeAAABundle(logger *slog.Logger) {
	// Retire the slot under the acceptance lock, so a reload already inside its
	// tail either installs before this runs or is refused by it. Without that,
	// a swap landing after the close reinstalls a live chain the daemon will
	// never close again (acceptReloadedAAA).
	aaaAcceptance.Lock()
	aaaAccountingLifetime.Lock()
	prev := aaaBundle.Swap(nil)
	aaaAccountingLifetime.Unlock()
	publishLocalIdentity.Lock()
	acceptedLocalIdentity.Store(nil)
	committedLocalIdentity.Store(nil)
	aaa.SetAcceptedLocalUsers(nil)
	aaa.SetAcceptedLoginSets(nil)
	apiAuthStageToken++
	apiAuthStaged.Store(false)
	publishLocalIdentity.Unlock()
	aaaBundleBootClaimed.Store(false)
	aaaAcceptanceRetired = true
	aaaAcceptance.Unlock()
	aaa.NotifyLoginChanged()

	closeRetiredAAABundle(prev, logger)
}

// liveLocalAuthorizer is the local backend's stable AAA contribution. External
// authorizers keep registry priority over it, while TACACS+ receives the same
// value as its fallback. A nil store in the accepted generation is the existing
// no-RBAC allow mode.
type liveLocalAuthorizer struct{}

func (liveLocalAuthorizer) local() identityAuthorizer {
	return identityAuthorizer{source: &acceptedLocalIdentity}
}

func (a liveLocalAuthorizer) Authorize(username, remoteAddr, command string, isReadOnly bool) bool {
	return a.local().Authorize(username, remoteAddr, command, isReadOnly)
}

// AuthorizeDetail implements authz.DetailAuthorizer so callers can name the
// profile that denied a command (such as request ai).
func (a liveLocalAuthorizer) AuthorizeDetail(username, remoteAddr, command string, isReadOnly bool) (bool, string) {
	return a.local().AuthorizeDetail(username, remoteAddr, command, isReadOnly)
}

func (a liveLocalAuthorizer) AuthorizeCommandArgs(username, remoteAddr, command string, args []string, peer string, isReadOnly bool) bool {
	return a.local().AuthorizeCommandArgs(username, remoteAddr, command, args, peer, isReadOnly)
}

// AuthorizeLocalScope implements aaa.LocalScopeAuthorizer.
func (a liveLocalAuthorizer) AuthorizeLocalScope(username, command string, args []string, isReadOnly bool) bool {
	return a.local().AuthorizeLocalScope(username, command, args, isReadOnly)
}

// AuthorizeExplicit implements aaa.ExplicitAuthorizer.
func (a liveLocalAuthorizer) AuthorizeExplicit(
	username, remoteAddr, canonicalPath string,
	tokens []string,
	isReadOnly bool,
) bool {
	return a.local().AuthorizeExplicit(username, remoteAddr, canonicalPath, tokens, isReadOnly)
}

// BindProfiles returns an authorizer that keeps one authentication result's
// profile names while reading the accepted profile definitions on each command.
func (a liveLocalAuthorizer) BindProfiles(profiles []string) aaa.Authorizer {
	return liveLocalProfileAuthorizer{profiles: append([]string(nil), profiles...)}
}

// liveCommittedLocalAuthorizer reads only committed local identity state
// (committedLocalIdentity), ignoring candidate Zone 2->3 reloads staged for
// listener migration before final commit.
type liveCommittedLocalAuthorizer struct{}

func (liveCommittedLocalAuthorizer) local() identityAuthorizer {
	return identityAuthorizer{source: &committedLocalIdentity}
}

func (a liveCommittedLocalAuthorizer) Authorize(username, remoteAddr, command string, isReadOnly bool) bool {
	return a.local().Authorize(username, remoteAddr, command, isReadOnly)
}

// AuthorizeDetail implements authz.DetailAuthorizer.
func (a liveCommittedLocalAuthorizer) AuthorizeDetail(username, remoteAddr, command string, isReadOnly bool) (bool, string) {
	return a.local().AuthorizeDetail(username, remoteAddr, command, isReadOnly)
}

func (a liveCommittedLocalAuthorizer) AuthorizeCommandArgs(username, remoteAddr, command string, args []string, peer string, isReadOnly bool) bool {
	return a.local().AuthorizeCommandArgs(username, remoteAddr, command, args, peer, isReadOnly)
}

// AuthorizeLocalScope implements aaa.LocalScopeAuthorizer.
func (a liveCommittedLocalAuthorizer) AuthorizeLocalScope(username, command string, args []string, isReadOnly bool) bool {
	return a.local().AuthorizeLocalScope(username, command, args, isReadOnly)
}

// AuthorizeExplicit implements aaa.ExplicitAuthorizer.
func (a liveCommittedLocalAuthorizer) AuthorizeExplicit(
	username, remoteAddr, canonicalPath string,
	tokens []string,
	isReadOnly bool,
) bool {
	return a.local().AuthorizeExplicit(username, remoteAddr, canonicalPath, tokens, isReadOnly)
}

// BindProfiles returns an authorizer bound to committed profile definitions.
func (liveCommittedLocalAuthorizer) BindProfiles(profiles []string) aaa.Authorizer {
	return identityProfileAuthorizer{source: &committedLocalIdentity, profiles: append([]string(nil), profiles...)}
}

// identityAuthorizer implements local identity authorization over source.
type identityAuthorizer struct {
	source *atomic.Pointer[acceptedLocalIdentityState]
}

func (a identityAuthorizer) store() (*acceptedLocalIdentityState, *authz.Store) {
	state := a.source.Load()
	if state == nil {
		return nil, nil
	}
	return state, state.authorizer
}

func (a identityAuthorizer) Authorize(username, remoteAddr, command string, isReadOnly bool) bool {
	_, store := a.store()
	return (authz.StoreAuthorizer{Store: store}).
		Authorize(username, remoteAddr, command, isReadOnly)
}

func (a identityAuthorizer) AuthorizeDetail(username, remoteAddr, command string, isReadOnly bool) (bool, string) {
	_, store := a.store()
	return (authz.StoreAuthorizer{Store: store}).
		AuthorizeDetail(username, remoteAddr, command, isReadOnly)
}

func (a identityAuthorizer) AuthorizeCommandArgs(username, remoteAddr, command string, args []string, peer string, isReadOnly bool) bool {
	_, store := a.store()
	return (authz.StoreAuthorizer{Store: store}).
		AuthorizeCommandArgs(username, remoteAddr, command, args, peer, isReadOnly)
}

// An absent or retired local identity fails closed. A live policy-free
// installation (state != nil with a nil store) preserves explicit no-RBAC reads
// for human and trusted internal identities while enforcing compiled bus
// profiles for plugins.
func (a identityAuthorizer) AuthorizeLocalScope(username, command string, args []string, isReadOnly bool) bool {
	state, store := a.store()
	if state == nil {
		return false
	}
	if store == nil {
		return (authz.StoreAuthorizer{Store: nil}).
			AuthorizeCommandArgs(username, "", command, args, "", isReadOnly)
	}
	return (authz.StoreAuthorizer{Store: store}).
		AuthorizeLocalScope(username, command, args, isReadOnly)
}

// An absent local identity fails closed. A live identity delegates to
// authz.StoreAuthorizer.AuthorizeExplicit.
func (a identityAuthorizer) AuthorizeExplicit(
	username, remoteAddr, canonicalPath string,
	tokens []string,
	isReadOnly bool,
) bool {
	state, store := a.store()
	if state == nil {
		return false
	}
	return (authz.StoreAuthorizer{Store: store}).
		AuthorizeExplicit(username, remoteAddr, canonicalPath, tokens, isReadOnly)
}

// liveLocalProfileAuthorizer judges one session against the profiles its login
// resolved, reading the accepted store on each command. The store is
// authz.SessionStore's answer, so on a policy-free box (nil store) a session
// that named profiles is judged by the built-in profiles, never allowed
// everything: a RADIUS Filter-Id of read-only stays read-only.
type liveLocalProfileAuthorizer struct {
	profiles []string
}

func (a liveLocalProfileAuthorizer) bound() identityProfileAuthorizer {
	return identityProfileAuthorizer{source: &acceptedLocalIdentity, profiles: a.profiles}
}

func (a liveLocalProfileAuthorizer) Authorize(username, remoteAddr, command string, isReadOnly bool) bool {
	return a.bound().Authorize(username, remoteAddr, command, isReadOnly)
}

// AuthorizeDetail implements authz.DetailAuthorizer so callers can name the
// profile that denied a command (such as request ai).
func (a liveLocalProfileAuthorizer) AuthorizeDetail(username, remoteAddr, command string, isReadOnly bool) (bool, string) {
	return a.bound().AuthorizeDetail(username, remoteAddr, command, isReadOnly)
}

func (a liveLocalProfileAuthorizer) AuthorizeCommandArgs(
	username, remoteAddr string,
	command string,
	args []string,
	peer string,
	isReadOnly bool,
) bool {
	return a.bound().AuthorizeCommandArgs(username, remoteAddr, command, args, peer, isReadOnly)
}

// AuthorizeLocalScope implements aaa.LocalScopeAuthorizer.
func (a liveLocalProfileAuthorizer) AuthorizeLocalScope(username, command string, args []string, isReadOnly bool) bool {
	return a.bound().AuthorizeLocalScope(username, command, args, isReadOnly)
}

// AuthorizeExplicit implements aaa.ExplicitAuthorizer.
func (a liveLocalProfileAuthorizer) AuthorizeExplicit(
	username, remoteAddr, canonicalPath string,
	tokens []string,
	isReadOnly bool,
) bool {
	return a.bound().AuthorizeExplicit(username, remoteAddr, canonicalPath, tokens, isReadOnly)
}

// identityProfileAuthorizer judges one session against bound profiles using the
// identity store loaded from source.
type identityProfileAuthorizer struct {
	source   *atomic.Pointer[acceptedLocalIdentityState]
	profiles []string
}

// sessionStore answers the store that judges a's session now, or nil for a
// session that named no profile while no store is accepted (allow-all).
func (a identityProfileAuthorizer) sessionStore() *authz.Store {
	state := a.source.Load()
	var store *authz.Store
	if state != nil {
		store = state.authorizer
	}
	return authz.SessionStore(store, a.profiles)
}

func (a identityProfileAuthorizer) Authorize(username, _, command string, isReadOnly bool) bool {
	store := a.sessionStore()
	if store == nil {
		return true
	}
	return store.AuthorizeWithProfiles(username, a.profiles, command, isReadOnly) != authz.Deny
}

func (a identityProfileAuthorizer) AuthorizeDetail(username, _, command string, isReadOnly bool) (bool, string) {
	store := a.sessionStore()
	if store == nil {
		return true, ""
	}
	action, denyingProfile := store.AuthorizeWithProfilesDetail(username, a.profiles, command, isReadOnly)
	return action != authz.Deny, denyingProfile
}

func (a identityProfileAuthorizer) AuthorizeCommandArgs(
	username, _ string,
	command string,
	args []string,
	peer string,
	isReadOnly bool,
) bool {
	store := a.sessionStore()
	if store == nil {
		return true
	}
	return store.AuthorizeWithProfiles(
		username,
		a.profiles,
		aaa.CanonicalCommand(command, args, peer),
		isReadOnly,
	) != authz.Deny
}

func (a identityProfileAuthorizer) AuthorizeLocalScope(username, command string, args []string, isReadOnly bool) bool {
	state := a.source.Load()
	if state == nil {
		return false
	}
	if len(a.profiles) == 0 {
		return false
	}
	allowed, supported := aaa.AuthorizeLocalScope(
		(authz.StoreAuthorizer{Store: state.authorizer}).BindProfiles(a.profiles),
		username,
		command,
		args,
		isReadOnly,
	)
	if !supported {
		return false
	}
	return allowed
}

func (a identityProfileAuthorizer) AuthorizeExplicit(
	username, remoteAddr, canonicalPath string,
	tokens []string,
	isReadOnly bool,
) bool {
	state := a.source.Load()
	if state == nil {
		return false
	}
	if len(a.profiles) == 0 {
		return false
	}
	allowed, supported := aaa.AuthorizeExplicit(
		(authz.StoreAuthorizer{Store: state.authorizer}).BindProfiles(a.profiles),
		username,
		remoteAddr,
		canonicalPath,
		tokens,
		isReadOnly,
	)
	if !supported {
		return false
	}
	return allowed
}

// acceptedLocalGenerationAuthorizer binds API fallback authorization to the
// store from the authentication generation while keeping the selected external
// bundle authorizer live.
type acceptedLocalGenerationAuthorizer struct {
	store         *authz.Store
	generation    uint64
	profiles      []string
	profilesBound bool
}

func (a acceptedLocalGenerationAuthorizer) generationHolds() bool {
	if a.generation == 0 {
		return false
	}
	live := acceptedLocalIdentity.Load()
	if live == nil {
		return false
	}
	return live.authzGeneration == a.generation
}

func (a acceptedLocalGenerationAuthorizer) Authorize(username, remoteAddr, command string, isReadOnly bool) bool {
	authorizer := a.currentAuthorizer()
	if authorizer == nil {
		return false
	}
	return authorizer.Authorize(username, remoteAddr, command, isReadOnly)
}

// AuthorizeDetail implements authz.DetailAuthorizer so callers can name the
// profile that denied a command (such as request ai).
func (a acceptedLocalGenerationAuthorizer) AuthorizeDetail(username, remoteAddr, command string, isReadOnly bool) (bool, string) {
	authorizer := a.currentAuthorizer()
	if authorizer == nil {
		return false, ""
	}
	if detailed, ok := authorizer.(authz.DetailAuthorizer); ok {
		return detailed.AuthorizeDetail(username, remoteAddr, command, isReadOnly)
	}
	return authorizer.Authorize(username, remoteAddr, command, isReadOnly), ""
}

func (a acceptedLocalGenerationAuthorizer) AuthorizeCommandArgs(username, remoteAddr, command string, args []string, peer string, isReadOnly bool) bool {
	authorizer := a.currentAuthorizer()
	if authorizer == nil {
		return false
	}
	if typed, ok := authorizer.(aaa.CommandArgsAuthorizer); ok {
		return typed.AuthorizeCommandArgs(username, remoteAddr, command, args, peer, isReadOnly)
	}
	return authorizer.Authorize(
		username,
		remoteAddr,
		aaa.CanonicalCommand(command, args, peer),
		isReadOnly,
	)
}

// AuthorizeLocalScope implements aaa.LocalScopeAuthorizer.
// No positive scope survives an authorization generation change or bundle
// retirement, and an unmapped external provider fails closed without calling
// any remote server.
func (a acceptedLocalGenerationAuthorizer) AuthorizeLocalScope(username, command string, args []string, isReadOnly bool) bool {
	if !a.generationHolds() {
		return false
	}
	bundle := aaaBundle.Load()
	if bundle == nil {
		return false
	}
	var local aaa.Authorizer = authz.StoreAuthorizer{Store: a.store}
	if a.profilesBound {
		local = acceptedLocalGenerationProfileFallback{
			store:      a.store,
			generation: a.generation,
			profiles:   a.profiles,
		}
	}
	authorizer := bundle.AuthorizerWithLocalFallback(local)
	if authorizer == nil {
		return false
	}
	if a.profilesBound {
		authorizer = aaa.BindProfiles(authorizer, a.profiles)
	}
	if !a.profilesBound && a.store == nil {
		if _, isLocalStore := authorizer.(authz.StoreAuthorizer); isLocalStore {
			return (authz.StoreAuthorizer{Store: nil}).
				AuthorizeCommandArgs(username, "", command, args, "", isReadOnly)
		}
	}
	allowed, supported := aaa.AuthorizeLocalScope(authorizer, username, command, args, isReadOnly)
	if !supported {
		return false
	}
	return allowed
}

// AuthorizeExplicit implements aaa.ExplicitAuthorizer.
// Generation retirement, bundle retirement, a missing store/authorizer, or an
// unsupported underlying authorizer fails closed.
func (a acceptedLocalGenerationAuthorizer) AuthorizeExplicit(
	username, remoteAddr, canonicalPath string,
	tokens []string,
	isReadOnly bool,
) bool {
	if !a.generationHolds() {
		return false
	}
	bundle := aaaBundle.Load()
	if bundle == nil {
		return false
	}
	var local aaa.Authorizer = authz.StoreAuthorizer{Store: a.store}
	if a.profilesBound {
		local = acceptedLocalGenerationProfileFallback{
			store:      a.store,
			generation: a.generation,
			profiles:   a.profiles,
		}
	}
	authorizer := bundle.AuthorizerWithLocalFallback(local)
	if authorizer == nil {
		return false
	}
	if a.profilesBound {
		authorizer = aaa.BindProfiles(authorizer, a.profiles)
	}
	allowed, supported := aaa.AuthorizeExplicit(authorizer, username, remoteAddr, canonicalPath, tokens, isReadOnly)
	if !supported {
		return false
	}
	return allowed
}

// BindProfiles keeps the successful result's profiles with its accepted store.
func (a acceptedLocalGenerationAuthorizer) BindProfiles(profiles []string) aaa.Authorizer {
	a.profiles = append([]string(nil), profiles...)
	a.profilesBound = true
	return a
}

func (a acceptedLocalGenerationAuthorizer) currentAuthorizer() aaa.Authorizer {
	bundle := aaaBundle.Load()
	if bundle == nil {
		return nil
	}
	var local aaa.Authorizer = authz.StoreAuthorizer{Store: a.store}
	if a.profilesBound {
		local = acceptedLocalGenerationProfileFallback{
			store:      a.store,
			generation: a.generation,
			profiles:   a.profiles,
		}
	}
	return bundle.AuthorizerWithLocalFallback(local)
}

type acceptedLocalGenerationProfileFallback struct {
	store      *authz.Store
	generation uint64
	profiles   []string
}

// Authorize judges the bound profiles against authz.SessionStore's answer, so
// a policy-free generation (nil store) judges a session that named profiles
// by the built-in profiles and allows everything only to one that named none.
func (a acceptedLocalGenerationProfileFallback) Authorize(username, _, command string, isReadOnly bool) bool {
	store := authz.SessionStore(a.store, a.profiles)
	if store == nil {
		return true
	}
	return store.AuthorizeWithProfiles(username, a.profiles, command, isReadOnly) != authz.Deny
}

// AuthorizeDetail implements authz.DetailAuthorizer so callers can name the
// profile that denied a command (such as request ai).
func (a acceptedLocalGenerationProfileFallback) AuthorizeDetail(username, _, command string, isReadOnly bool) (bool, string) {
	store := authz.SessionStore(a.store, a.profiles)
	if store == nil {
		return true, ""
	}
	action, denyingProfile := store.AuthorizeWithProfilesDetail(username, a.profiles, command, isReadOnly)
	return action != authz.Deny, denyingProfile
}

func (a acceptedLocalGenerationProfileFallback) AuthorizeCommandArgs(
	username, _ string,
	command string,
	args []string,
	peer string,
	isReadOnly bool,
) bool {
	store := authz.SessionStore(a.store, a.profiles)
	if store == nil {
		return true
	}
	return store.AuthorizeWithProfiles(
		username,
		a.profiles,
		aaa.CanonicalCommand(command, args, peer),
		isReadOnly,
	) != authz.Deny
}

// AuthorizeLocalScope implements aaa.LocalScopeAuthorizer.
// Generation retirement or an empty profile binding fails closed. A
// policy-free generation (nil store) judges the bound profiles by the built-in
// ones (authz.StoreAuthorizer.BindProfiles).
func (a acceptedLocalGenerationProfileFallback) AuthorizeLocalScope(username, command string, args []string, isReadOnly bool) bool {
	if a.generation == 0 {
		return false
	}
	live := acceptedLocalIdentity.Load()
	if live == nil {
		return false
	}
	if live.authzGeneration != a.generation {
		return false
	}
	if len(a.profiles) == 0 {
		return false
	}
	allowed, supported := aaa.AuthorizeLocalScope(
		(authz.StoreAuthorizer{Store: a.store}).BindProfiles(a.profiles),
		username,
		command,
		args,
		isReadOnly,
	)
	if !supported {
		return false
	}
	return allowed
}

// AuthorizeExplicit implements aaa.ExplicitAuthorizer.
// Generation retirement, an empty profile binding, or ReservedRecoveryProfile
// fails closed. A policy-free generation judges the bound profiles by the
// built-in ones, which hold no explicit grant.
func (a acceptedLocalGenerationProfileFallback) AuthorizeExplicit(
	username, remoteAddr, canonicalPath string,
	tokens []string,
	isReadOnly bool,
) bool {
	if a.generation == 0 {
		return false
	}
	live := acceptedLocalIdentity.Load()
	if live == nil {
		return false
	}
	if live.authzGeneration != a.generation {
		return false
	}
	if len(a.profiles) == 0 {
		return false
	}
	allowed, supported := aaa.AuthorizeExplicit(
		(authz.StoreAuthorizer{Store: a.store}).BindProfiles(a.profiles),
		username,
		remoteAddr,
		canonicalPath,
		tokens,
		isReadOnly,
	)
	if !supported {
		return false
	}
	return allowed
}

// liveAAABundleAuthenticator authenticates against the live AAA bundle's chain
// (RADIUS/TACACS backends plus the local backend) once infra setup installs it.
// It reads the atomic slot on every call, mirroring liveAAABundleAuthorizer, so
// a rebuilt chain takes effect without restarting the surface that holds it
// (AC-2: RADIUS/TACACS admins authenticate on web).
//
// The indirection is what makes a reload reach a surface wired at startup. A
// captured bundle.Authenticator cannot follow a swap: it IS the retired chain,
// so ssh kept authenticating against a shared secret the operator had rotated.
//
// fallback supplies local credentials before a bundle exists or while its
// backends are unavailable. A terminal rejection permits only a successful
// local recovery-profile result from the separately stored ZeFS super-admin.
// Ordinary config users cannot override the chain's rejection.
type liveAAABundleAuthenticator struct {
	fallback aaa.Authenticator
}

func (a liveAAABundleAuthenticator) Authenticate(request aaa.AuthRequest) (aaa.AuthResult, error) {
	if bundle := aaaBundle.Load(); bundle != nil && bundle.Authenticator != nil {
		result, err := bundle.Authenticator.Authenticate(request)
		if err == nil && result.Authenticated {
			// Password sessions must retain their login profiles without
			// retaining the retired TACACS+ client across a reload.
			result.Authorizer = aaa.AuthorizerForResult(liveAAABundleAuthorizer{}, result)
			return result, nil
		}
		if a.fallback != nil {
			if fres, ferr := a.fallback.Authenticate(request); ferr == nil && fres.Authenticated {
				if errors.Is(err, aaa.ErrAuthRejected) {
					if fres.Source == aaa.SourceLocal {
						if slices.Contains(fres.Profiles, aaa.ReservedRecoveryProfile) {
							if gateErr := aaa.CheckLoginService(request.Username, &fres, request.Service); gateErr != nil {
								return aaa.AuthResult{}, gateErr
							}
							return fres, nil
						}
					}
					return result, err
				}
				if gateErr := aaa.CheckLoginService(request.Username, &fres, request.Service); gateErr != nil {
					return aaa.AuthResult{}, gateErr
				}
				return fres, nil
			}
		}
		return result, err
	}
	if a.fallback != nil {
		fres, ferr := a.fallback.Authenticate(request)
		if ferr == nil {
			if fres.Authenticated {
				if gateErr := aaa.CheckLoginService(request.Username, &fres, request.Service); gateErr != nil {
					return aaa.AuthResult{}, gateErr
				}
			}
		}
		return fres, ferr
	}
	return aaa.AuthResult{}, aaa.ErrAuthRejected
}

type liveAAABundleAuthorizer struct{}

func (liveAAABundleAuthorizer) Authorize(username, remoteAddr, command string, isReadOnly bool) bool {
	bundle := aaaBundle.Load()
	if bundle == nil {
		// FAIL CLOSED. No accepted AAA bundle means no policy was ever
		// installed, so nothing here can say what this operator may run
		// (owner ruling, 2026-09-04: "we should fail close - no user no
		// login").
		//
		// A fallback to the local policy was tried and reverted the same day.
		// It made a box that declares no system.authorization profile allow
		// EVERY command while its chain was broken, because falling back to a
		// policy means falling back to what it says and an absent one says
		// allow. A daemon that cannot build the chain its config describes
		// must not be the daemon that authorizes most freely.
		//
		// AUTHENTICATION still fails over: ssh starts and the local accounts
		// answer (infra_setup.go). The two halves answer differently on
		// purpose. A login costs nothing and is how the operator sees the
		// failure; a command under no policy is the thing being refused.
		return false
	}
	if bundle.Authorizer == nil {
		// No local RBAC configured (no system.authorization profiles).
		return true
	}
	return bundle.Authorizer.Authorize(username, remoteAddr, command, isReadOnly)
}

// AuthorizeDetail implements authz.DetailAuthorizer so callers can name the
// profile that denied a command (such as request ai).
func (liveAAABundleAuthorizer) AuthorizeDetail(username, remoteAddr, command string, isReadOnly bool) (bool, string) {
	bundle := aaaBundle.Load()
	if bundle == nil {
		return false, ""
	}
	if bundle.Authorizer == nil {
		return true, ""
	}
	if detailed, ok := bundle.Authorizer.(authz.DetailAuthorizer); ok {
		return detailed.AuthorizeDetail(username, remoteAddr, command, isReadOnly)
	}
	return bundle.Authorizer.Authorize(username, remoteAddr, command, isReadOnly), ""
}

func (liveAAABundleAuthorizer) AuthorizeCommandArgs(
	username, remoteAddr, command string,
	args []string,
	peer string,
	isReadOnly bool,
) bool {
	bundle := aaaBundle.Load()
	if bundle == nil {
		// Fail closed, as Authorize does. The two methods MUST answer alike: a
		// caller refused by one and allowed by the other would see a command
		// permitted by name and denied by its arguments.
		return false
	}
	if bundle.Authorizer == nil {
		return true
	}
	if typed, ok := bundle.Authorizer.(aaa.CommandArgsAuthorizer); ok {
		return typed.AuthorizeCommandArgs(username, remoteAddr, command, args, peer, isReadOnly)
	}
	return bundle.Authorizer.Authorize(
		username,
		remoteAddr,
		aaa.CanonicalCommand(command, args, peer),
		isReadOnly,
	)
}

// AuthorizeLocalScope implements aaa.LocalScopeAuthorizer.
// A retired or absent bundle denies; a live bundle whose selected authorizer is
// nil preserves explicit no-RBAC mode for human and trusted internal identities
// while still enforcing compiled bus profiles for plugins; an unsupported
// provider fails closed.
func (liveAAABundleAuthorizer) AuthorizeLocalScope(username, command string, args []string, isReadOnly bool) bool {
	bundle := aaaBundle.Load()
	if bundle == nil {
		return false
	}
	if bundle.Authorizer == nil {
		return (authz.StoreAuthorizer{Store: nil}).
			AuthorizeCommandArgs(username, "", command, args, "", isReadOnly)
	}
	allowed, supported := aaa.AuthorizeLocalScope(bundle.Authorizer, username, command, args, isReadOnly)
	if !supported {
		return false
	}
	return allowed
}

// AuthorizeExplicit implements aaa.ExplicitAuthorizer.
// A retired or absent bundle, a bundle with no authorizer installed (for
// non-plugin identities), or an unsupported authorizer fails closed.
func (liveAAABundleAuthorizer) AuthorizeExplicit(
	username, remoteAddr, canonicalPath string,
	tokens []string,
	isReadOnly bool,
) bool {
	bundle := aaaBundle.Load()
	if bundle == nil {
		return false
	}
	if bundle.Authorizer == nil {
		return (authz.StoreAuthorizer{Store: nil}).
			AuthorizeExplicit(username, remoteAddr, canonicalPath, tokens, isReadOnly)
	}
	allowed, supported := aaa.AuthorizeExplicit(bundle.Authorizer, username, remoteAddr, canonicalPath, tokens, isReadOnly)
	if !supported {
		return false
	}
	return allowed
}

// BindProfiles keeps one authentication result's profile names with the live
// bundle authorizer. Without it, aaa.BindProfiles returns this value unchanged
// and a bound session is authorized by USERNAME instead, which is the lookup
// the binding exists to replace: a TACACS+ priv-lvl answer and a `ze init`
// break-glass recovery grant are both keyed by profile and by nothing else
// (internal/component/aaa/login_profiles.go, AuthorizerForResult).
func (liveAAABundleAuthorizer) BindProfiles(profiles []string) aaa.Authorizer {
	return liveAAABundleProfileAuthorizer{profiles: append([]string(nil), profiles...)}
}

// liveAAABundleProfileAuthorizer is one session's view of the live bundle
// authorizer. It re-reads the atomic slot on every command and re-binds the
// profiles to whatever authorizer the slot now holds.
//
// Password results and public-key logins both bind through this live view.
// Only profile names are retained; the current bundle supplies the server and
// local policy when the session enters its next command.
type liveAAABundleProfileAuthorizer struct {
	profiles []string
}

func (a liveAAABundleProfileAuthorizer) Authorize(username, remoteAddr, command string, isReadOnly bool) bool {
	bundle := aaaBundle.Load()
	if bundle == nil {
		// No accepted AAA bundle: startup has not installed authorization yet,
		// or shutdown has retired it. Deny, as liveAAABundleAuthorizer does.
		return false
	}
	return a.bound(bundle).Authorize(username, remoteAddr, command, isReadOnly)
}

// AuthorizeDetail implements authz.DetailAuthorizer so callers can name the
// profile that denied a command (such as request ai).
func (a liveAAABundleProfileAuthorizer) AuthorizeDetail(username, remoteAddr, command string, isReadOnly bool) (bool, string) {
	bundle := aaaBundle.Load()
	if bundle == nil {
		return false, ""
	}
	authorizer := a.bound(bundle)
	if detailed, ok := authorizer.(authz.DetailAuthorizer); ok {
		return detailed.AuthorizeDetail(username, remoteAddr, command, isReadOnly)
	}
	return authorizer.Authorize(username, remoteAddr, command, isReadOnly), ""
}

// bound answers bundle's authorizer bound to a's profiles. A bundle with no
// authorizer (no local RBAC contributed) binds authz.StoreAuthorizer{}, whose
// BindProfiles judges named profiles by the built-in ones and keeps the
// allow-all only for a session that named none. MUST be called with a
// non-nil bundle.
func (a liveAAABundleProfileAuthorizer) bound(bundle *aaa.Bundle) aaa.Authorizer {
	var authorizer aaa.Authorizer = authz.StoreAuthorizer{}
	if bundle.Authorizer != nil {
		authorizer = bundle.Authorizer
	}
	return aaa.BindProfiles(authorizer, a.profiles)
}

func (a liveAAABundleProfileAuthorizer) AuthorizeCommandArgs(
	username, remoteAddr, command string,
	args []string,
	peer string,
	isReadOnly bool,
) bool {
	bundle := aaaBundle.Load()
	if bundle == nil {
		// Fail closed, as Authorize does. The two methods MUST answer alike: a
		// caller refused by one and allowed by the other would see a command
		// permitted by name and denied by its arguments.
		return false
	}
	authorizer := a.bound(bundle)
	if typed, ok := authorizer.(aaa.CommandArgsAuthorizer); ok {
		return typed.AuthorizeCommandArgs(username, remoteAddr, command, args, peer, isReadOnly)
	}
	return authorizer.Authorize(
		username,
		remoteAddr,
		aaa.CanonicalCommand(command, args, peer),
		isReadOnly,
	)
}

// AuthorizeLocalScope implements aaa.LocalScopeAuthorizer.
// A retired or absent bundle denies. Otherwise the profiles are bound to the
// current bundle authorizer (bound) and evaluated strictly locally: with no
// bundle authorizer the built-in profiles judge them, and an empty binding
// fails closed rather than treating an unmapped remote session as no-RBAC.
func (a liveAAABundleProfileAuthorizer) AuthorizeLocalScope(username, command string, args []string, isReadOnly bool) bool {
	bundle := aaaBundle.Load()
	if bundle == nil {
		return false
	}
	allowed, supported := aaa.AuthorizeLocalScope(a.bound(bundle), username, command, args, isReadOnly)
	if !supported {
		return false
	}
	return allowed
}

// AuthorizeExplicit implements aaa.ExplicitAuthorizer.
// A retired or absent bundle, an empty profile binding,
// ReservedRecoveryProfile, or an unsupported authorizer fails closed. A bundle
// with no authorizer installed judges the bound profiles by the built-in ones,
// which hold no explicit grant.
func (a liveAAABundleProfileAuthorizer) AuthorizeExplicit(
	username, remoteAddr, canonicalPath string,
	tokens []string,
	isReadOnly bool,
) bool {
	bundle := aaaBundle.Load()
	if bundle == nil {
		return false
	}
	if len(a.profiles) == 0 {
		return false
	}
	allowed, supported := aaa.AuthorizeExplicit(a.bound(bundle), username, remoteAddr, canonicalPath, tokens, isReadOnly)
	if !supported {
		return false
	}
	return allowed
}

// liveAAABundleAccountant records commands against the AAA bundle installed at
// the moment of each call. It issues its own task ids, so one command's START
// and STOP stay paired across a reload that replaces the chain between them.
type liveAAABundleAccountant struct {
	mu     sync.Mutex
	nextID uint64
	tasks  map[string]liveAAAAccountingTask
}

// liveAAAAccountingTask is one command in flight: the bundle whose accountant
// took its START, that accountant, and the task id it issued.
type liveAAAAccountingTask struct {
	bundle     *aaa.Bundle
	accountant aaa.Accountant
	taskID     string
}

func newLiveAAABundleAccountant() *liveAAABundleAccountant {
	return &liveAAABundleAccountant{
		tasks: make(map[string]liveAAAAccountingTask),
	}
}

// acquireAccountingBundle pairs selection with a lifetime reference, so a
// concurrent swap cannot close the accountant before it accepts START.
func acquireAccountingBundle() *aaa.Bundle {
	aaaAccountingLifetime.Lock()
	defer aaaAccountingLifetime.Unlock()
	bundle := aaaBundle.Load()
	if bundle == nil || bundle.Accountant == nil {
		return nil
	}
	refs := aaaAccountingLifetime.active[bundle]
	if refs == nil {
		refs = &aaaAccountingReferences{}
		aaaAccountingLifetime.active[bundle] = refs
	}
	refs.commands++
	return bundle
}

// releaseAccountingBundle MUST follow the command's STOP. The last command
// closes a retired bundle only after releasing the lifetime mutex.
func releaseAccountingBundle(bundle *aaa.Bundle) {
	aaaAccountingLifetime.Lock()
	refs := aaaAccountingLifetime.active[bundle]
	refs.commands--
	if refs.commands != 0 {
		aaaAccountingLifetime.Unlock()
		return
	}
	delete(aaaAccountingLifetime.active, bundle)
	retired, logger := refs.retired, refs.logger
	aaaAccountingLifetime.Unlock()
	if retired {
		if err := bundle.Close(); err != nil && logger != nil {
			logger.Warn("aaa: retired accounting bundle close error", "error", err)
		}
	}
}

func (a *liveAAABundleAccountant) CommandStart(username, remoteAddr, command string) string {
	return a.commandStart(username, remoteAddr, command, nil)
}

func (a *liveAAABundleAccountant) CommandStartArgs(username, remoteAddr string, tokens []string) string {
	return a.commandStart(username, remoteAddr, "", tokens)
}

func (a *liveAAABundleAccountant) commandStart(username, remoteAddr, command string, tokens []string) string {
	bundle := acquireAccountingBundle()
	if bundle == nil {
		return ""
	}
	accountant := bundle.Accountant
	var taskID string
	if typed, ok := accountant.(aaa.CommandArgsAccountant); ok && tokens != nil {
		taskID = typed.CommandStartArgs(username, remoteAddr, tokens)
	} else {
		if tokens != nil {
			command = aaa.CanonicalCommand("", tokens, "*")
		}
		taskID = accountant.CommandStart(username, remoteAddr, command)
	}

	a.mu.Lock()
	a.nextID++
	liveTaskID := strconv.FormatUint(a.nextID, 10)
	a.tasks[liveTaskID] = liveAAAAccountingTask{
		bundle:     bundle,
		accountant: accountant,
		taskID:     taskID,
	}
	a.mu.Unlock()
	return liveTaskID
}

func (a *liveAAABundleAccountant) CommandStop(taskID, username, remoteAddr, command string) {
	a.commandStop(taskID, username, remoteAddr, command, nil)
}

func (a *liveAAABundleAccountant) CommandStopArgs(taskID, username, remoteAddr string, tokens []string) {
	a.commandStop(taskID, username, remoteAddr, "", tokens)
}

func (a *liveAAABundleAccountant) commandStop(taskID, username, remoteAddr, command string, tokens []string) {
	if taskID == "" {
		return
	}
	a.mu.Lock()
	task, ok := a.tasks[taskID]
	if ok {
		delete(a.tasks, taskID)
	}
	a.mu.Unlock()
	if !ok {
		return
	}
	// RFC 8907 Section 8.3: "Start and stop records for the same event MUST
	// have matching task_id argument values." Keep the original accountant
	// and its server configuration alive for both records.
	defer releaseAccountingBundle(task.bundle)
	if typed, ok := task.accountant.(aaa.CommandArgsAccountant); ok && tokens != nil {
		typed.CommandStopArgs(task.taskID, username, remoteAddr, tokens)
		return
	}
	if tokens != nil {
		command = aaa.CanonicalCommand("", tokens, "*")
	}
	task.accountant.CommandStop(task.taskID, username, remoteAddr, command)
}
