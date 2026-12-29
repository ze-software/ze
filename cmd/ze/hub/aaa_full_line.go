// Design: docs/architecture/aaa-tacacs.md -- the second look at the instance form of a command
// Related: aaa_lifecycle.go -- the live authorizers, whose first look judges the bare command
//
// Each authorizer here reads the same policy for the second look
// (aaa.FullLineDenier) as it reads for the first one, and refuses where the
// first one refuses for want of a policy.

package hub

import (
	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/authz"
)

// DeniesFullLine implements aaa.FullLineDenier over the accepted store.
func (a liveLocalAuthorizer) DeniesFullLine(username string, bare, full []string, isReadOnly bool) bool {
	return a.local().DeniesFullLine(username, bare, full, isReadOnly)
}

// DeniesFullLine implements aaa.FullLineDenier over the committed store.
func (a liveCommittedLocalAuthorizer) DeniesFullLine(username string, bare, full []string, isReadOnly bool) bool {
	return a.local().DeniesFullLine(username, bare, full, isReadOnly)
}

func (a identityAuthorizer) DeniesFullLine(username string, bare, full []string, isReadOnly bool) bool {
	_, store := a.store()
	return (authz.StoreAuthorizer{Store: store}).DeniesFullLine(username, bare, full, isReadOnly)
}

// DeniesFullLine implements aaa.FullLineDenier over the profiles the login
// resolved.
func (a liveLocalProfileAuthorizer) DeniesFullLine(username string, bare, full []string, isReadOnly bool) bool {
	return a.bound().DeniesFullLine(username, bare, full, isReadOnly)
}

// DeniesFullLine implements aaa.FullLineDenier over the bound profiles.
func (a identityProfileAuthorizer) DeniesFullLine(username string, bare, full []string, isReadOnly bool) bool {
	store := a.sessionStore()
	if store == nil {
		return false
	}
	return store.DeniesFullLineWithProfiles(username, a.profiles, bare, full, isReadOnly)
}

// DeniesFullLine implements aaa.FullLineDenier. A retired bundle denies.
func (a acceptedLocalGenerationAuthorizer) DeniesFullLine(username string, bare, full []string, isReadOnly bool) bool {
	authorizer := a.currentAuthorizer()
	if authorizer == nil {
		return true
	}
	return aaa.DeniesFullLine(authorizer, username, bare, full, isReadOnly)
}

// DeniesFullLine implements aaa.FullLineDenier over the store of the
// authentication generation.
func (a acceptedLocalGenerationProfileFallback) DeniesFullLine(username string, bare, full []string, isReadOnly bool) bool {
	store := authz.SessionStore(a.store, a.profiles)
	if store == nil {
		return false
	}
	return store.DeniesFullLineWithProfiles(username, a.profiles, bare, full, isReadOnly)
}

// DeniesFullLine implements aaa.FullLineDenier. A retired or absent bundle
// denies. A bundle with no authorizer has no local profile to read.
func (liveAAABundleAuthorizer) DeniesFullLine(username string, bare, full []string, isReadOnly bool) bool {
	bundle := aaaBundle.Load()
	if bundle == nil {
		return true
	}
	if bundle.Authorizer == nil {
		return false
	}
	return aaa.DeniesFullLine(bundle.Authorizer, username, bare, full, isReadOnly)
}

// DeniesFullLine implements aaa.FullLineDenier over the live bundle, bound to
// the profiles the login resolved. A retired or absent bundle denies.
func (a liveAAABundleProfileAuthorizer) DeniesFullLine(username string, bare, full []string, isReadOnly bool) bool {
	bundle := aaaBundle.Load()
	if bundle == nil {
		return true
	}
	return aaa.DeniesFullLine(a.bound(bundle), username, bare, full, isReadOnly)
}
