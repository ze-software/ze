// Design: docs/architecture/hub-architecture.md -- a root Ze that cannot change to the configured daemon user

package hub

import (
	"testing"

	"github.com/stretchr/testify/require"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/privilege"
)

// daemonUserText is a configuration that names user, or none when it is empty.
func daemonUserText(user string) string {
	if user == "" {
		return "set system host router\n"
	}
	return "set environment daemon user " + user + "\n"
}

func daemonUserTree(t *testing.T, user string) *zeconfig.Tree {
	t.Helper()
	tree, err := zeconfig.ParseTreeForValidation(daemonUserText(user))
	require.NoError(t, err)
	return tree
}

// asRootZe makes this test a start of a root Ze, and restores what it changed.
func asRootZe(t *testing.T) {
	t.Helper()
	saved := processUID
	processUID = func() int { return 0 }
	resetServicesNotStarted()
	t.Cleanup(func() {
		processUID = saved
		resetServicesNotStarted()
	})
}

// VALIDATES: a root Ze on a store on disk refuses a change that sets the daemon user,
// through the check that a commit, an import, a reload and a fleet push all pass.
// PREVENTS: an accepted setting that ends every later start, with no router to correct.
func TestRootZeRefusesADaemonUser(t *testing.T) {
	require.NoError(t, zeconfig.VerifyPluginConfigContent(daemonUserText("nobody")),
		"a Ze that is not root on a store on disk can use the setting")

	release := holdRootStore(daemonUserTree(t, ""), "/perm/ze", hubFollowed{})
	t.Cleanup(release)
	err := zeconfig.VerifyPluginConfigContent(daemonUserText("nobody"))
	require.ErrorContains(t, err, "environment daemon user nobody cannot take effect")
	require.ErrorContains(t, err, "delete environment daemon user")
	require.ErrorContains(t, err, "chown -R nobody /perm/ze")
	require.NoError(t, zeconfig.VerifyPluginConfigContent(daemonUserText("")))

	release()
	require.NoError(t, zeconfig.VerifyPluginConfigContent(daemonUserText("nobody")))
}

// VALIDATES: a router that started with the setting stored accepts its other changes,
// and the return to the configuration it started with. Another user is refused.
// PREVENTS: a router that starts and then accepts no commit.
func TestRootZeKeepsTheUserItIgnored(t *testing.T) {
	asRootZe(t)
	t.Cleanup(holdRootStore(daemonUserTree(t, "nobody"), "/perm/ze", hubFollowed{}))
	require.NoError(t, zeconfig.VerifyPluginConfigContent(daemonUserText("nobody")))
	require.ErrorContains(t, zeconfig.VerifyPluginConfigContent(daemonUserText("daemon")), "daemon user daemon")
}

// VALIDATES: a start that finds the setting stored goes on and reports it once. The text
// of a pushed file is refused instead, because the stored configuration is there to run.
// PREVENTS: a router that does not start and cannot be corrected.
func TestRootStartIgnoresAStoredDaemonUser(t *testing.T) {
	asRootZe(t)
	cfg := privilege.DropConfig{User: "nobody"}

	refusal := settleDaemonUser(cfg, true, "/perm/ze", true)
	require.NotNil(t, refusal)
	require.Contains(t, refusal.Error(), "nobody")
	require.Empty(t, servicesNotStartedSnapshot())

	require.Nil(t, settleDaemonUser(cfg, true, "/perm/ze", false))
	t.Cleanup(holdRootStore(daemonUserTree(t, "nobody"), "/perm/ze", hubFollowed{}))
	require.Len(t, servicesNotStartedSnapshot(), 1)
	found := checkServicesNotStarted(diagnostic.DoctorCheckContext{})
	require.Len(t, found, 1)
	require.Equal(t, codeDoctorServiceNotStarted, found[0].Code)
	require.Contains(t, found[0].Message, "environment daemon user nobody cannot take effect")
	require.Contains(t, found[0].Message, daemonUserIgnoredEffect)
	require.Contains(t, found[0].Fix, "delete environment daemon user, then commit")
}

// VALIDATES: the report ends when an accepted change removes the setting, and comes back
// when Ze returns to the configuration that holds it.
// PREVENTS: a fault reported on a corrected router, or a stored setting with no report.
func TestDaemonUserReportFollowsTheConfiguration(t *testing.T) {
	asRootZe(t)
	t.Cleanup(holdRootStore(daemonUserTree(t, "nobody"), "/perm/ze", hubFollowed{}))

	reconcileDaemonUser(daemonUserTree(t, "nobody"))
	require.Len(t, servicesNotStartedSnapshot(), 1)
	reconcileDaemonUser(daemonUserTree(t, ""))
	require.Empty(t, servicesNotStartedSnapshot())
	reconcileDaemonUser(daemonUserTree(t, "nobody"))
	require.Len(t, servicesNotStartedSnapshot(), 1)
}

// VALIDATES: a user that only an override names is in the configuration Ze runs, so each
// later change holds it too and passes.
// PREVENTS: a root Ze started with ze.environment.daemon.user that refuses every commit.
func TestRootZeAcceptsTheUserOfAnOverride(t *testing.T) {
	asRootZe(t)
	t.Cleanup(env.ResetCache)
	t.Setenv("ze.environment.daemon.user", "nobody")
	env.ResetCache()
	tree := daemonUserTree(t, "")
	zeconfig.ApplyConfigPathOverrides(tree, nil)
	t.Cleanup(holdRootStore(tree, "/perm/ze", hubFollowed{}))

	require.Len(t, servicesNotStartedSnapshot(), 1)
	require.NoError(t, zeconfig.VerifyPluginConfigContent(daemonUserText("nobody")))
}

// VALIDATES: on a device that follows a hub, the fix says to correct the hub's copy.
// PREVENTS: a fix that the device refuses, because its configuration comes from the hub.
func TestManagedRootZeNamesTheHub(t *testing.T) {
	asRootZe(t)
	t.Cleanup(holdRootStore(daemonUserTree(t, "nobody"), "/perm/ze", hubFollowed{managed: true, client: "edge1"}))
	found := checkServicesNotStarted(diagnostic.DoctorCheckContext{})
	require.Len(t, found, 1)
	require.Contains(t, found[0].Fix, "edge1")
	require.Contains(t, found[0].Fix, "ZE_USER=nobody")
}

// VALIDATES: the warning of a root start names steps that work on its store.
// PREVENTS: advice to commit the setting that Ze then refuses.
func TestRootWarningNamesAStepThatWorks(t *testing.T) {
	onDisk := opererr.New("p", "w", rootStartFix(true, "/perm/ze")).Fix()
	require.Contains(t, onDisk, "chown -R <user> /perm/ze")
	require.NotContains(t, onDisk, "environment")
	require.Contains(t, rootStartFix(false, ""), "environment { daemon { user <user>; } }")
}
