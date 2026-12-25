// Design: docs/architecture/resolve.md -- single declaration of the known Team Cymru AS-lookup zone
// Related: cymru.go -- CymruResolver, which takes its zone from configuration
// Related: internal/component/config/system/register_known_servers.go -- completion suggestion consumer

package cymru

// KnownZone is the single declaration of the public Team Cymru DNS zone
// offered by completion and refusal fixes. No client uses it unless the
// operator configured it or passed it on the command line.
const KnownZone = "asn.cymru.com"

// KnownZoneComment describes KnownZone in configuration completion.
const KnownZoneComment = "Team Cymru. Names an AS number, and gives the origin AS of an address"
