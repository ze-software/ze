// Design: docs/architecture/config/syntax.md -- daemon-startup authorization extraction
// Related: ssh.go -- SSH server config extraction from the same tree
// Detail: authz_match.go -- the line each command is authorized as, and the entries that reach one

package infra

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp/syntax"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// infraLogger is the daemon-startup config-extraction logger (lazy init).
var infraLogger = slogutil.LazyLoggerWithDesc("config.infra", "Startup configuration infrastructure validation")

// ExtractAuthUsers returns the local user credentials the `system` subtree
// describes. The subtree is in resolved map form, which is what
// config.Tree.ToMap() produces and what config.Provider.Get("system") returns.
//
// A nil or shapeless subtree yields no users. Every caller treats that as "this
// configuration authenticates nobody", which denies, so the empty result is the
// closed answer rather than a permissive one.
//
// Users and their public keys come back sorted by name. The map form has no
// order of its own, and a caller that merges or logs the result needs one.
func ExtractAuthUsers(system map[string]any) []authz.UserConfig {
	auth, ok := system["authentication"].(map[string]any)
	if !ok {
		return nil
	}
	entries, ok := auth["user"].(map[string]any)
	if !ok {
		return nil
	}
	users := make([]authz.UserConfig, 0, len(entries))
	for name, raw := range entries {
		entry, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		uc := authz.UserConfig{Name: name}
		if pw, ok := entry["password"].(string); ok {
			uc.Hash = pw
		}
		uc.Profiles = leafListValues(entry["profile"])
		uc.PublicKeys = extractPublicKeys(entry["public-keys"])
		if ls, ok := entry["login-service"].(string); ok {
			uc.LoginSet = ls
		}
		users = append(users, uc)
	}
	slices.SortFunc(users, func(a, b authz.UserConfig) int { return strings.Compare(a.Name, b.Name) })
	return users
}

// extractPublicKeys reads the `public-keys` keyed list of one user entry.
func extractPublicKeys(raw any) []authz.SSHPublicKey {
	entries, ok := raw.(map[string]any)
	if !ok {
		return nil
	}
	keys := make([]authz.SSHPublicKey, 0, len(entries))
	for name, rawKey := range entries {
		entry, ok := rawKey.(map[string]any)
		if !ok {
			continue
		}
		pk := authz.SSHPublicKey{Name: name}
		if t, ok := entry["type"].(string); ok {
			pk.Type = t
		}
		if k, ok := entry["key"].(string); ok {
			pk.Key = k
		}
		keys = append(keys, pk)
	}
	if len(keys) == 0 {
		return nil
	}
	slices.SortFunc(keys, func(a, b authz.SSHPublicKey) int { return strings.Compare(a.Name, b.Name) })
	return keys
}

// leafListValues reads a YANG leaf-list from resolved map form. Tree.ToMap
// collapses a one-member leaf-list to a plain string and emits []string for
// more, while the same value arrives as []any after a JSON round trip, so all
// three shapes are accepted.
func leafListValues(raw any) []string {
	switch v := raw.(type) {
	case string:
		if v == "" {
			return nil
		}
		return []string{v}
	case []string:
		return slices.Clone(v)
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	}
	return nil
}

// validateAuthorizationProfile refuses a profile that holds an entry no command
// can be compared with (authz.Entry.Validate), or two entries with one number in a
// section. register.go gives it to config, so validation, a commit and a reload refuse the
// profile, and a start keeps it and reports it. A pushed file is refused before the
// boot too, unless an external plugin is declared: the start then judges it
// (judgeConfigBeforeBoot, cmd/ze/pushed_config.go).
func validateAuthorizationProfile(profile *config.Tree, name string) error {
	for _, section := range []string{"run", "edit"} {
		container := profile.GetContainer(section)
		if container == nil {
			continue
		}
		keys := make(map[uint32]string)
		for _, item := range container.GetListOrdered("entry") {
			entry, ok := authzEntry(item.Key, item.Value)
			if !ok {
				continue
			}
			if first, taken := keys[entry.Number]; taken {
				return &config.CodedError{
					Code: diagnostic.CodeConfigAuthzProfile,
					Err:  sameNumberEntries(name, section, first, item.Key),
				}
			}
			keys[entry.Number] = item.Key
			if err := entry.Validate(); err != nil {
				return &config.CodedError{
					Code: diagnostic.CodeConfigAuthzProfile,
					Err:  uncomparableEntry(name, section, item.Key, &entry, err),
				}
			}
		}
	}
	return nil
}

// sameNumberEntries answers the operator error of two entries of a section whose
// keys are one number, such as 10 and 010, which the list holds as two entries.
func sameNumberEntries(profile, section, first, second string) error {
	var tb textbuf.Buffer
	problem := tb.Str("authorization profile \"").Str(profile).Str("\", ").Str(section).Str(" entries ").Str(first).
		Str(" and ").Str(second).Str(" have the same number").String()
	fix := tb.Reset().Str("rename system authorization profile ").Str(configtext.QuoteToken(profile)).Byte(' ').Str(section).
		Str(" entry ").Str(second).Str(" to <another number>").String()
	return opererr.New(problem,
		"the number alone orders the entries, so it does not say which of the two decides a command both match; a start asks the deny entry first", fix)
}

// uncomparableEntry answers the operator error of the entry written under key,
// which authz.Entry.Validate refused with cause.
func uncomparableEntry(profile, section, key string, entry *authz.Entry, cause error) error {
	var tb textbuf.Buffer
	tb.Str("authorization profile \"").Str(profile).Str("\", ").Str(section).Str(" entry ").Str(key)
	value := "\"<a regular expression>\""
	switch {
	case entry.Match == "":
		tb.Str(" has no match")
		value = "\"<command>\""
	case !entry.Regex:
		tb.Str(": ").Quoted(entry.Match).Str(" is not written as a command line is: one space between two words, none at its ends, and quotes only around a word that is empty or holds white space, a quote or a backslash")
		value = "\"<command>\""
		if line, readable := authz.LinePrefix(entry.Match); readable {
			value = configtext.QuoteToken(line)
		}
	default:
		tb.Str(": \"").Str(entry.Match).Str("\" is not a regular expression Ze can read")
		if fault, ok := errors.AsType[*syntax.Error](cause); ok {
			tb.Str(" (").Str(fault.Code.String()).Byte(')')
		}
	}
	problem := tb.String()
	fix := tb.Reset().Str("set system authorization profile ").Str(configtext.QuoteToken(profile)).Byte(' ').Str(section).
		Str(" entry ").Str(key).Str(" match ").Str(value).String()
	return opererr.New(problem, "no command can be compared with it, so the entry cannot decide anything; Ze names one such entry at a time", fix)
}

// ValidateAuthzConfig checks that no profile, login-service set, user,
// tacacs-profile, or radius entry names a reserved identifier. register.go gives
// it to config as a tree validator. A login-service name no set defines is
// refused by the YANG leafref on each referring leaf, and a profile name that is
// neither defined nor built-in by the authz-profile ze:reference source of each
// referring leaf (Validator.ValidateReferences), each naming the entries it
// accepts. The entries of a profile are validateAuthorizationProfile's.
func ValidateAuthzConfig(tree *config.Tree) error {
	sys := tree.GetContainer("system")
	if sys == nil {
		return nil
	}

	if authzContainer := sys.GetContainer("authorization"); authzContainer != nil {
		for name := range authzContainer.GetList("profile") {
			// Fail closed: reserved names live outside the config namespace (the
			// break-glass recovery profile and the trusted internal identity). They are
			// un-typeable by construction, so this only fires on a hand-crafted tree,
			// but rejecting it here keeps an operator from ever defining a profile that
			// collides with a reserved allow-all name (spec R-8).
			if aaa.IsReservedName(name) {
				return fmt.Errorf("authorization profile %q uses a reserved name", name)
			}
		}

		for name := range authzContainer.GetList("login-service") {
			if aaa.IsReservedName(name) {
				return fmt.Errorf("authorization login-service %q uses a reserved name", name)
			}
		}
	}

	// Check user, tacacs-profile, and radius references for reserved names. A
	// name nothing defines is refused by its leafref or ze:reference source.
	auth := sys.GetContainer("authentication")
	if auth == nil {
		return nil
	}

	for username, userTree := range auth.GetList("user") {
		if aaa.IsReservedName(username) {
			return fmt.Errorf("user %q uses a reserved name", username)
		}
		for _, pn := range userTree.GetSlice("profile") {
			if aaa.IsReservedName(pn) {
				return fmt.Errorf("user %q references reserved profile %q", username, pn)
			}
		}
		if ls, ok := userTree.Get("login-service"); ok {
			if aaa.IsReservedName(ls) {
				return fmt.Errorf("user %q references reserved login-service %q", username, ls)
			}
		}
	}

	// Check tacacs-profile priv-lvl -> profile and login-service references for
	// reserved names, on the same footing as the user references above.
	for level, entry := range auth.GetList("tacacs-profile") {
		for _, pn := range entry.GetSlice("profile") {
			if aaa.IsReservedName(pn) {
				return fmt.Errorf("tacacs-profile %q references reserved profile %q", level, pn)
			}
		}
		if ls, ok := entry.Get("login-service"); ok {
			if aaa.IsReservedName(ls) {
				return fmt.Errorf("tacacs-profile %q references reserved login-service %q", level, ls)
			}
		}
	}

	if radius := auth.GetContainer("radius"); radius != nil {
		if ls, ok := radius.Get("login-service"); ok {
			if aaa.IsReservedName(ls) {
				return fmt.Errorf("radius references reserved login-service %q", ls)
			}
		}
	}

	return nil
}

// ExtractLoginServices returns the named login-service sets the `system`
// subtree describes, in resolved map form (as config.Tree.ToMap() produces).
// Returns an empty map when no system/authorization/login-service section
// exists. For every defined login-service entry, the returned map holds a
// non-nil slice ([]string{} when no service is listed) so an empty set is
// always distinct from an absent set.
func ExtractLoginServices(system map[string]any) map[string][]string {
	sets := make(map[string][]string)
	authzMap, ok := system["authorization"].(map[string]any)
	if !ok {
		// refuse-by-default: guards aaa.SetAcceptedLoginSets -- absent
		// authorization section yields an empty set map so any restricted
		// login-service reference fails closed.
		return sets
	}
	entries, ok := authzMap["login-service"].(map[string]any)
	if !ok {
		// refuse-by-default: guards aaa.SetAcceptedLoginSets -- absent
		// login-service section yields an empty set map so any restricted
		// login-service reference fails closed.
		return sets
	}
	for name, raw := range entries {
		entry, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		services := leafListValues(entry["service"])
		if services == nil {
			services = []string{}
		}
		sets[name] = services
	}
	return sets
}

// ExtractAuthzStore extracts authorization profiles and user assignments from a
// parsed config tree. Returns nil when the configuration neither defines a
// system.authorization profile nor names one anywhere.
func ExtractAuthzStore(tree *config.Tree) (*authz.Store, error) {
	return extractAuthzConfig(tree)
}

// Returns a populated Store when the configuration defines a profile under
// system.authorization or names one in a leaf declaring the authz-profile
// ze:reference source (a user, a TACACS+ privilege level, a RADIUS default),
// and nil otherwise. The store holds the operator's profiles and every built-in
// profile the operator did not redefine. User-to-profile assignments come from
// system.authentication.user[*].profile (leaf-list). The error is the YANG
// loader's, when the schema the references or the match entries are read
// against cannot be loaded.
func extractAuthzConfig(tree *config.Tree) (*authz.Store, error) {
	sys := tree.GetContainer("system")
	if sys == nil {
		return nil, nil //nolint:nilnil // no system block: no authz store, and nothing failed
	}

	var profiles map[string]*config.Tree
	if authzContainer := sys.GetContainer("authorization"); authzContainer != nil {
		profiles = authzContainer.GetList("profile")
	}
	named, err := namedProfiles(tree)
	if err != nil {
		return nil, err
	}
	if len(profiles) == 0 && len(named) == 0 {
		// refuse-by-default: guards ExtractAuthzStore -- a nil store is
		// the "no authorization configured" answer, so it is given only when no
		// profile is defined and none is named, built-in ones included.
		return nil, nil //nolint:nilnil // no profile defined or named: no authz store, and nothing failed
	}

	store := operatorProfiles(profiles)

	// Extract user → profile assignments from authentication block
	if auth := sys.GetContainer("authentication"); auth != nil {
		for username, userTree := range auth.GetList("user") {
			profileNames := userTree.GetSlice("profile")
			if len(profileNames) > 0 {
				store.AssignProfiles(username, profileNames)
			}
		}
	}

	// Warn about match entries that match neither a known builtin command nor a
	// config permission string (AC-9). Warning only — plugins may register
	// commands dynamically at runtime. It runs before the built-in profiles are
	// installed, so only the operator's own entries are judged.
	if err := validateMatchEntries(store); err != nil {
		return nil, err
	}

	store.InstallBuiltinProfiles()
	return store, nil
}

// operatorProfiles answers a store of the profiles the configuration defines, with no
// built-in profile and no user.
func operatorProfiles(profiles map[string]*config.Tree) *authz.Store {
	store := authz.NewStore()
	for name, profileTree := range profiles {
		p := authz.Profile{Name: name}

		if runContainer := profileTree.GetContainer("run"); runContainer != nil {
			p.Run = extractAuthzSection(runContainer)
		}

		if editContainer := profileTree.GetContainer("edit"); editContainer != nil {
			p.Edit = extractAuthzSection(editContainer)
		}

		// validateAuthorizationProfile refuses an entry nothing can be compared
		// with everywhere but at start, where the profile is kept and the entry
		// refuses by its action.
		store.AddProfile(p)
	}
	return store
}

// namedProfiles answers every authorization profile name the configuration
// names: each value of a leaf that declares the authz-profile ze:reference
// source, whichever component's module declares it. Reading the source rather
// than a list of leaves lets a TACACS+ or RADIUS mapping that names only a
// built-in profile put authorization in use without this package naming them.
func namedProfiles(tree *config.Tree) ([]string, error) {
	schema, err := yang.DefaultLoader()
	if err != nil {
		return nil, fmt.Errorf("authorization profile references: YANG schema: %w", err)
	}
	return yang.NewValidator(schema).ReferenceSourceValues(tree.ToPluginMap(), authz.ProfileReferenceSource), nil
}

// validateMatchEntries warns about profile match entries that match neither a
// line of a known builtin command nor a config permission string. This is a
// best-effort check because plugins register commands dynamically at runtime.
// A YANG loader failure is returned, not treated as an empty command set: an
// empty set would warn on every entry and hide the cause.
func validateMatchEntries(store *authz.Store) error {
	unknown, err := unknownMatchEntries(store)
	if err != nil {
		return err
	}
	for i := range unknown {
		// An entry no line is written as decides by its action (authz.Entry.matches):
		// a deny one denies every command that reaches it. The start reports it with
		// its profile (validateAuthorizationProfile).
		if !writtenAsLine(unknown[i].match) {
			continue
		}
		refusal := unknown[i].refusal()
		infraLogger().LogAttrs(context.Background(), slog.LevelWarn, refusal.Problem(), refusal.LogAttrs(
			slog.String("code", codeDoctorAuthzMatchUnknownCommand),
			slog.String("profile", unknown[i].profile),
			slog.String("section", unknown[i].section),
			slog.String("match", unknown[i].match))...)
	}
	return nil
}

// unknownMatchEntries returns the prefix entries of the store that match
// neither a line of a builtin command nor a config permission string, ordered by
// profile, section and number. An entry is compared with the line the dispatcher
// authorizes, each mandatory value in its place (commandForms), so `request peer
// 192.0.2.9 pause` is known and `request peer pause` is returned.
// Regex entries are never returned: they cannot be prefix-checked.
func unknownMatchEntries(store *authz.Store) ([]unknownMatchEntry, error) {
	schema, err := yang.DefaultLoader()
	if err != nil {
		return nil, fmt.Errorf("authorization match entries: YANG schema: %w", err)
	}
	forms := commandForms(yang.BuildCommandTree(schema))

	var unknown []unknownMatchEntry
	store.WalkEntries(func(profileName, section string, e authz.Entry) {
		if e.Regex {
			return // regex entries can't be prefix-checked
		}
		match := strings.ToLower(e.Match)
		words := authz.PrefixWords(match)
		for _, form := range forms {
			if entryReaches(words, form) {
				return
			}
		}
		if matchesConfigPermission(match) {
			return
		}
		unknown = append(unknown, newUnknownMatchEntry(profileName, section, &e, forms))
	})
	slices.SortStableFunc(unknown, func(a, b unknownMatchEntry) int {
		return cmp.Or(cmp.Compare(a.profile, b.profile), cmp.Compare(a.section, b.section), cmp.Compare(a.number, b.number))
	})
	return unknown, nil
}

// matchesConfigPermission reports whether a lowercased prefix entry reaches a
// config permission string (plugin.ConfigAuthStrings), or the line that opens a
// plugin debug session (plugin.AdHocSessionCommand). These are not
// dispatcher commands, so the command registry does not know them, yet every
// surface that changes configuration asks the authorizer with them. The entry
// reaches one when it is a word-boundary prefix of the string (`config`,
// `config commit`), which is how the authorizer matches it, or when the string
// is a word-boundary prefix of the entry (`config commit client-edge.conf`),
// because a session on a named stored configuration asks the string followed
// by one space and the configuration's name.
func matchesConfigPermission(match string) bool {
	for _, permission := range append(plugin.ConfigAuthStrings(), plugin.AdHocSessionCommand) {
		if isWordPrefix(match, permission) {
			return true
		}
		if isWordPrefix(permission, match) {
			return true
		}
	}
	return false
}

// isWordPrefix reports whether prefix is s, or the start of s followed by a
// space: the word-boundary rule the authorizer applies to a prefix entry.
func isWordPrefix(prefix, s string) bool {
	if !strings.HasPrefix(s, prefix) {
		return false
	}
	if len(s) == len(prefix) {
		return true
	}
	return s[len(prefix)] == ' '
}

// extractAuthzSection extracts a run or edit authorization section from the config tree.
func extractAuthzSection(container *config.Tree) authz.Section {
	var s authz.Section

	if v, ok := container.Get("default-action"); ok {
		if v == "allow" {
			s.Default = authz.Allow
		}
	}

	for _, item := range container.GetListOrdered("entry") {
		if entry, ok := authzEntry(item.Key, item.Value); ok {
			s.Entries = append(s.Entries, entry)
		}
	}

	// The entries are asked in the order of their numbers. Two with one number
	// (sameNumberEntries) reach this only at start, and the deny entry is first.
	slices.SortStableFunc(s.Entries, func(a, b authz.Entry) int {
		return cmp.Or(cmp.Compare(a.Number, b.Number), cmp.Compare(a.Action, b.Action))
	})

	return s
}

// authzEntry reads the entry of a section written under key. It answers false for
// a key that is no uint32, which the parser refuses before a tree holds it.
func authzEntry(key string, tree *config.Tree) (authz.Entry, bool) {
	number, err := strconv.ParseUint(key, 10, 32)
	if err != nil {
		return authz.Entry{}, false
	}
	entry := authz.Entry{Number: uint32(number)}
	if v, ok := tree.Get("action"); ok {
		if v == "allow" {
			entry.Action = authz.Allow
		}
	}
	if v, ok := tree.Get("match"); ok {
		entry.Match = v
	}
	if v, ok := tree.Get("regex"); ok {
		entry.Regex = v == "true"
	}
	return entry, true
}
