// Design: docs/architecture/testing/interop.md -- URL-sourced policy address group against nginx over trusted HTTPS.
// Related: check_address_group_url_nginx.go -- checker body.
// Related: prepare_address_group_url_nginx.go -- nginx peer and ephemeral IP-SAN TLS preparation.
package bgp

func init() {
	specialCheckers[scenarioAddressGroupURLNginx] = checkAddressGroupURLNginx
}
