// Design: docs/architecture/testing/qemu-integration.md -- the plugin tests whose ze starts as root and drops itself
// Related: privilege_drop_fixture.go -- the setup and the checks

package fixture

// The root steps around a ze that drops to the sshd account by itself: the
// ownership it starts from, and what its processes and files hold afterwards.
func init() {
	Register("plugin/privilege-drop-setup-daemon", privilegeDropStep(setupDropDaemon))
	Register("plugin/privilege-drop-setup-store", privilegeDropStep(setupDropStore))
	Register("plugin/privilege-drop-check-daemon", privilegeDropStep(checkDropDaemon))
	Register("plugin/privilege-drop-check-store", privilegeDropStep(checkDropStore))
	Register("plugin/privilege-drop-check-restarted", privilegeDropStep(checkDropRestarted))
	Register("plugin/privilege-drop-check-stopped", privilegeDropStep(checkDropStopped))
	Register("plugin/privilege-drop-check-root-store", privilegeDropStep(checkDropRootStore))
}
