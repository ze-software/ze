package hub

import (
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/authz"
)

func allowAliceStore() *authz.Store {
	s := authz.NewStore()
	s.AddProfile(authz.Profile{Name: "op", Run: authz.Section{Default: authz.Allow}})
	s.AssignProfiles("alice", []string{"op"})
	return s
}

func denyAliceStore() *authz.Store {
	s := authz.NewStore()
	s.AddProfile(authz.Profile{Name: "none", Run: authz.Section{Default: authz.Deny}})
	s.AssignProfiles("alice", []string{"none"})
	return s
}

// TestStandingRightSeesTheStoredIdentity validates AC-21 and AC-31: asking a
// StandingRight between SetAcceptedLocalUsers/SetAcceptedLoginSets and
// acceptedLocalIdentity.Store sees the old identity, and the next Check after
// the store completes asks again because NotifyLoginChanged moved after Store.
// It also covers publish, stage, restore on rollback, bundle swap (same vs
// different), and closeAAABundle.
func TestStandingRightSeesTheStoredIdentity(t *testing.T) {
	resetAAABundleForTest(t)

	allowState := newAcceptedLocalIdentity(nil, allowAliceStore(), nil, "")
	publishAcceptedLocalIdentity(allowState)

	right := aaa.NewStandingRight(liveLocalAuthorizer{}, "alice", "127.0.0.1", "show fleet devices", true)
	assert.True(t, right.Check(), "initial identity allows")

	var midCheck atomic.Bool
	var midResult atomic.Bool
	t.Cleanup(func() { beforeStoreAcceptedLocalIdentity = nil })
	beforeStoreAcceptedLocalIdentity = func() {
		midCheck.Store(true)
		midResult.Store(right.Check())
	}

	denyState := newAcceptedLocalIdentity(nil, denyAliceStore(), nil, "")
	publishAcceptedLocalIdentity(denyState)
	assert.True(t, midCheck.Swap(false), "hook must fire during publish")
	assert.True(t, midResult.Load(), "check between setters and Store sees old cached answer")
	assert.False(t, right.Check(), "next check after NotifyLoginChanged sees new stored identity")

	// Stage back to allow and restore on rollback back to deny.
	right2 := aaa.NewStandingRight(liveLocalAuthorizer{}, "alice", "127.0.0.1", "show fleet devices", true)
	assert.False(t, right2.Check())

	stagedAllow := newAcceptedLocalIdentity(nil, allowAliceStore(), nil, "")
	beforeStoreAcceptedLocalIdentity = nil
	prior := stageManagementLocalIdentity(stagedAllow)
	assert.True(t, aaa.NewStandingRight(liveLocalAuthorizer{}, "alice", "127.0.0.1", "show fleet devices", true).Check())

	right3 := aaa.NewStandingRight(liveLocalAuthorizer{}, "alice", "127.0.0.1", "show fleet devices", true)
	assert.True(t, right3.Check())

	beforeStoreAcceptedLocalIdentity = func() {
		midCheck.Store(true)
		midResult.Store(right3.Check())
	}
	restoreManagementLocalIdentity(prior)
	beforeStoreAcceptedLocalIdentity = nil
	assert.True(t, midCheck.Swap(false), "hook must fire during restore")
	assert.True(t, midResult.Load(), "check between restore setters and Store sees staged allow")
	assert.False(t, right3.Check(), "next check after restore NotifyLoginChanged sees rolled-back deny")

	// stageReloadedAAA / installAAABundle / restoreStagedAAA / closeAAABundle.
	bundle1 := &aaa.Bundle{}
	bundle2 := &aaa.Bundle{}
	beforeInstall := aaa.LoginChangeCount()
	priorB, ok := stageReloadedAAA(bundle1)
	assert.True(t, ok)
	assert.Equal(t, beforeInstall+1, aaa.LoginChangeCount(), "installing new bundle increments count")

	sameInstall := aaa.LoginChangeCount()
	_ = installAAABundle(bundle1)
	assert.Equal(t, sameInstall, aaa.LoginChangeCount(), "installing same bundle moves nothing")

	beforeSwap := aaa.LoginChangeCount()
	prior2, ok := stageReloadedAAA(bundle2)
	assert.True(t, ok)
	assert.Equal(t, beforeSwap+1, aaa.LoginChangeCount())

	beforeRestore := aaa.LoginChangeCount()
	restoreStagedAAA(bundle2, prior2, nil)
	assert.Equal(t, beforeRestore+1, aaa.LoginChangeCount(), "restoring prior bundle increments count")
	_ = priorB

	beforeClose := aaa.LoginChangeCount()
	closeAAABundle(nil)
	assert.Equal(t, beforeClose+1, aaa.LoginChangeCount(), "closeAAABundle increments count at end")
}
