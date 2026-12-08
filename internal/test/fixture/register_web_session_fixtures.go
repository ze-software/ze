// Design: docs/functional-tests.md -- compiled fixtures a .ci drives
// Related: ui_fixture_web_window_timeout.go -- a web user's confirmed commit times out
// Related: ui_fixture_web_resume_after_restart.go -- web intent survives a daemon restart
// Related: ui_fixture_web_recover_change_file.go -- /config/recover on a planted change file

package fixture

// The steps of one story that a .ci runs around a daemon restart are separate
// fixtures, one name per step.
func init() {
	Register("ui/web-confirmed-commit-timeout", uiDriver(webConfirmedCommitTimeout))
	Register("ui/web-resume-after-restart-stage", uiDriver(webResumeStage))
	Register("ui/web-resume-after-restart-resume", uiDriver(webResumeCommit))
	Register("ui/web-recover-change-file-stage", uiDriver(webRecoverStage))
	Register("ui/web-recover-change-file-plant", uiDriver(webRecoverPlant))
	Register("ui/web-recover-change-file-recover", uiDriver(webRecoverRecover))
}
