// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- registration of the nftables listing judge
// Related: netfilter_nft_check_fixture.go -- the judge and its checks file

package fixture

func init() {
	Register("netfilter/nft-check", nftCheckTable)
}
