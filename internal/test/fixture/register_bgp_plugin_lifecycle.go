// Design: docs/architecture/testing/ci-format.md -- compiled functional-test observers
// Overview: plugin_fixture_rpki_unversioned.go -- AC-3/AC-4 unversioned accept-routes observer
// Overview: plugin_fixture_gr_retention.go -- AC-9/AC-10/AC-11 GR retention and NOTIFICATION observers

package fixture

func init() {
	Register("plugin/rpki-unversioned-decision-after-withdraw", rpkiUnversionedAfterWithdrawDriver, StopsDaemon)
	Register("plugin/gr-retained-count-on-tcp-loss", grRetentionDriver("gr-retained-count", true), StopsDaemon)
	Register("plugin/gr-notification-retains-no-route", grRetentionDriver("gr-notification-no-retain", false), StopsDaemon)
}
