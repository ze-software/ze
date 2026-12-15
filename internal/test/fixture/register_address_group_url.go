// Design: docs/architecture/address-group-owner.md -- registration of URL, show, scheme, container-view, and completion fixtures.
// Related: netfilter_fixture_address_group_url.go -- the URL, show, scheme, and container-view drivers.
// Related: ui_fixture_address_group_completion.go -- the interactive tab-completion driver.

package fixture

func init() {
	Register("plugin/address-group-url-update", addressGroupURLUpdate)
	Register("plugin/address-group-url-refresh-followed", addressGroupURLRefreshFollowed)
	Register("plugin/address-group-url-not-modified", addressGroupURLNotModified)
	Register("plugin/address-group-restart-keeps-members", addressGroupRestartKeepsMembers)
	Register("plugin/address-group-unfetched-refused", addressGroupUnfetchedRefused)
	Register("plugin/address-group-show", addressGroupShowCommand)
	Register("plugin/address-group-url-schemes", addressGroupURLSchemes)
	Register("plugin/address-group-container-destination-view", addressGroupContainerDestinationView)
	Register("ui/address-group-source-completion", addressGroupSourceCompletion)
}
