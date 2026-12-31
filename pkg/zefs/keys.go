// Design: docs/architecture/zefs-format.md -- ZeFS key definitions
// Related: registry.go -- MustRegister and KeyEntry types

package zefs

import "strings"

// Registered storage keys, shared by live trees and ZeFS artifacts. Callers
// reference these declarations instead of hardcoding registered key strings.
var (
	KeySSHUsername              = MustRegister(KeyEntry{Pattern: "meta/ssh/{host}/{port}/username", Description: "SSH authentication username"})
	KeySSHPassword              = MustRegister(KeyEntry{Pattern: "meta/ssh/{host}/{port}/password", Description: "SSH password (bcrypt hash)", Private: true})
	KeySSHDefault               = MustRegister(KeyEntry{Pattern: "meta/ssh/default", Description: "Default remote target (host/port)"})
	KeyLocalAdminUsername       = MustRegister(KeyEntry{Pattern: "meta/auth/local/username", Description: "Local administrative username"})
	KeyLocalAdminPassword       = MustRegister(KeyEntry{Pattern: "meta/auth/local/password", Description: "Local administrative password (bcrypt hash)", Private: true})
	KeyLocalAdminAuthorizedKeys = MustRegister(KeyEntry{Pattern: "meta/auth/local/authorized-keys", Description: "Local administrative SSH public keys"})
	KeyInstanceName             = MustRegister(KeyEntry{Pattern: "meta/instance/name", Description: "Router instance name"})
	KeyInstanceManaged          = MustRegister(KeyEntry{Pattern: "meta/instance/managed", Description: "Managed mode flag (true/false)"})
	KeyManagedHubAddress        = MustRegister(KeyEntry{Pattern: "meta/managed/hub/address", Description: "Hub address (host:port) a managed client reaches on its first start, written by ze init --managed"})
	KeyManagedHubToken          = MustRegister(KeyEntry{Pattern: "meta/managed/hub/token", Description: "Secret a managed client authenticates to its hub with on its first start", Private: true})
	KeyManagedHubCA             = MustRegister(KeyEntry{Pattern: "meta/managed/hub/ca", Description: "Hub certificate authority root (PEM) a managed client authenticates its hub against when its config names no ca"})
	KeyManagedHubTrust          = MustRegister(KeyEntry{Pattern: "meta/managed/hub/trust", Description: "How a managed client with no stored hub root gets one: first-use keeps the authority the hub presents on the first connection"})
	KeyWebCert                  = MustRegister(KeyEntry{Pattern: "meta/web/cert", Description: "HTTPS certificate (PEM)", Private: true})
	KeyWebKey                   = MustRegister(KeyEntry{Pattern: "meta/web/key", Description: "HTTPS private key (PEM)", Private: true})
	KeyInstanceAdminDisabled    = MustRegister(KeyEntry{Pattern: "meta/instance/admin-disabled", Description: "Admin login disabled (RADIUS-only)"})
	KeyOSPFAuthBootCount        = MustRegister(KeyEntry{Pattern: "meta/ospf/auth/boot-count", Description: "OSPFv2 cryptographic-auth boot count (4-byte, RFC 7474 monotonic high word)"})
	KeyHistoryMax               = MustRegister(KeyEntry{Pattern: "meta/history/max", Description: "Maximum history entries per mode"})
	KeyHistory                  = MustRegister(KeyEntry{Pattern: "meta/history/{username}/{mode}", Description: "Per-user command history"})
	KeyConfigActive             = MustRegister(KeyEntry{Pattern: "meta/config/{name}/active", Description: "Active config version pointer"})
	KeyConfigCandidate          = MustRegister(KeyEntry{Pattern: "meta/config/{name}/candidate", Description: "Pending config version pointer"})
	KeyConfigRollback           = MustRegister(KeyEntry{Pattern: "meta/config/{name}/rollback", Description: "Previous active config version pointer"})
	KeyConfigRecovery           = MustRegister(KeyEntry{Pattern: "meta/config/{name}/recovery", Description: "Last config version that ran on this router"})
	KeyConfigFileCommit         = MustRegister(KeyEntry{Pattern: "meta/config/{name}/file-commit", Description: "Durable explicit-file commit intent", Private: true})
	KeyConfigConfirmPending     = MustRegister(KeyEntry{Pattern: "meta/config/{name}/confirm-pending", Description: "Open confirmed-commit window: owner, deadline and rollback config (JSON)", Private: true})
	KeyConfigHeld               = MustRegister(KeyEntry{Pattern: "meta/config/{name}/held", Description: "Hub copy of the configuration a managed client holds: its bytes, hash, activation time and any revert decision (JSON)", Private: true})
	KeyOSPFGRFact               = MustRegister(KeyEntry{Pattern: "meta/ospf/gr-fact-{instance}", Description: "OSPF graceful restart state"})
	KeyFileActive               = MustRegister(KeyEntry{Pattern: "file/active/{basename}", Description: "Current active config file"})
	KeyFileCandidate            = MustRegister(KeyEntry{Pattern: "file/candidate/{basename}", Description: "Candidate config file"})
	KeyFileDraft                = MustRegister(KeyEntry{Pattern: "file/draft/{basename}", Description: "Draft config file (in progress)"})
	KeyFileVersion              = MustRegister(KeyEntry{Pattern: "file/{date}/{basename}", Description: "Historical config version entry (sha256:<hex> naming its object)"})
	KeyObject                   = MustRegister(KeyEntry{Pattern: "object/{hex}", Description: "Config version bytes, named by their SHA-256"})
	KeyFileTemplate             = MustRegister(KeyEntry{Pattern: "file/template/{basename}", Description: "Config template (merged with discovery on first boot)"})
	KeyConfigLastKnownGood      = MustRegister(KeyEntry{Pattern: "meta/config/last-known-good", Description: "SHA-256 hash of validated seed config"})
	KeyMachineID                = MustRegister(KeyEntry{Pattern: "meta/instance/machine-id", Description: "Stable machine identity (hex string)"})
	KeyDebugProfile             = MustRegister(KeyEntry{Pattern: "debug/profile/{name}", Description: "Named debug profile (JSON)"})
	KeyIRRPrefixCache           = MustRegister(KeyEntry{Pattern: "meta/irr/{name}", Description: "Legacy firewall IRR prefix list, per ASN/AS-SET (JSON); the irr plugin converts each to a dataset and removes it"})

	// Persisted runtime state (see ai/rules/architecture.md). These live in
	// the shared store instead of loose files so appliance state is managed.
	KeyDDoSDetectBaseline   = MustRegister(KeyEntry{Pattern: "meta/ddos/detect-baseline", Description: "ddos-detect rolling PPS/BPS baseline snapshot (JSON)"})
	KeyTrafficTCSnapshot    = MustRegister(KeyEntry{Pattern: "meta/traffic/tc-snapshot", Description: "traffic-usage original-qdisc snapshot for restore (JSON)"})
	KeyNTPLastTime          = MustRegister(KeyEntry{Pattern: "meta/ntp/last-time", Description: "NTP last-known monotonic time (RFC3339)"})
	KeyBFDAuthSeq           = MustRegister(KeyEntry{Pattern: "meta/bfd/auth/{session}", Description: "BFD meticulous-keyed TX sequence number, per session (RFC 5880)"})
	KeyRIRDelegation        = MustRegister(KeyEntry{Pattern: "meta/rir/delegation", Description: "ASN-to-registry delegation table refreshed by 'update resolve rir'"})
	KeyConfigPreviousActive = MustRegister(KeyEntry{Pattern: "meta/config/health-revert-previous", Description: "Pre-change active config snapshot for health-check auto-revert"})
	KeyConfigLastGoodPushed = MustRegister(KeyEntry{Pattern: "meta/config/last-known-good-pushed", Description: "SHA-256 of the last health-confirmed pushed config"})
	KeyConfigActiveHash     = MustRegister(KeyEntry{Pattern: "meta/config/active-hash", Description: "SHA-256 of the running active config (fleet drift detection)"})
	KeyConfigUpdateHistory  = MustRegister(KeyEntry{Pattern: "meta/config/update-history", Description: "Self-update event history (JSON)"})
)

// The certificate authority Ze issues its own components' certificates from.
// The root CERTIFICATE is public material an operator copies into a peer's
// trust anchor, so it stays listable. The root KEY is Private, which keeps its
// pattern out of "ze data registered". The flag controls discovery only.
// Live trees enforce 0600 for every frame; blob artifacts protect all their
// values with the enclosing file's 0600 mode.
//
// They are their own declaration rather than two more lines of the block above,
// so that a later key added here does not read as an edit to every var in that
// block. The documentation drift check reads a Go declaration whole.
var (
	KeyCACert = MustRegister(KeyEntry{Pattern: "meta/ca/cert", Description: "Local CA root certificate (PEM)"})
	KeyCAKey  = MustRegister(KeyEntry{Pattern: "meta/ca/key", Description: "Local CA root private key (PEM)", Private: true})
)

var (
	KeyConfigRestoreIntent   = MustRegister(KeyEntry{Pattern: "meta/config/filter-restore/intent", Description: "Unsettled selected configuration and filter publication", Private: true})
	KeyConfigRestoreManifest = MustRegister(KeyEntry{Pattern: "meta/config/filter-restore/{stamp}/manifest", Description: "Version-bound manifest of saved and native filter records", Private: true})
	KeyConfigRestoreObject   = MustRegister(KeyEntry{Pattern: "meta/config/filter-restore/{stamp}/object/{digest}", Description: "Immutable filter input captured by a selected restore", Private: true})
)

// The IRR data the irr plugin (internal/plugins/irr) fetches, schedules and
// stores, so a restart enforces the lists it enforced before. The plugin is
// the only writer of the dataset, pointer, binding and generation keys;
// bgp-filter-irr and firewall-irr read them, and each consumer writes its own
// interest key, which tells the owner what to fetch
// (docs/architecture/irr-owner.md). A dataset key ends in the digest of its
// value, so a write never replaces the bytes a pointer already names. The
// pointer is written only after the dataset it names, so a consumer never
// reads a pointer to nothing, and a pointer write that fails leaves the old
// pointer naming the old copy.
//
// DatasetValueMax bounds one binary prefix dataset value shared by the IRR and
// address-group owners: 500,000 IPv4 prefixes at five bytes and 500,000 IPv6
// prefixes at seventeen bytes are 11,000,000 bytes, and the header and digest
// fit in what is left. Its base64 form is 16,000,000 bytes, which leaves room
// for the JSON envelope inside the 16 MiB RPC message (rpc.MaxMessageSize).
const DatasetValueMax = 12_000_000

// IRRDatasetValueMax is the IRR dataset key bound, derived from DatasetValueMax.
const IRRDatasetValueMax = DatasetValueMax

var (
	KeyIRRDataset    = MustRegister(KeyEntry{Pattern: "meta/irr-data/{server}/{as-set}/{digest}", Description: "IRR prefix dataset of one AS-SET from one server, keyed by its own SHA-256 (binary, digest-checked)", ValueMax: IRRDatasetValueMax})
	KeyIRRSet        = MustRegister(KeyEntry{Pattern: "meta/irr-set/{as-set}", Description: "The IRR dataset currently enforced for one AS-SET (JSON pointer)"})
	KeyIRRASN        = MustRegister(KeyEntry{Pattern: "meta/irr-asn/{asn}", Description: "The AS-SET used for one AS number, and whether PeeringDB answered: the one it registers, or the AS number's own registration when it registers none or did not answer (JSON)"})
	KeyIRRGeneration = MustRegister(KeyEntry{Pattern: "meta/irr-generation", Description: "IRR dataset generation, raised on every pointer write or removal, and when an AS number's AS-SET is announced (4-byte counter)"})
	KeyIRRInterest   = MustRegister(KeyEntry{Pattern: "meta/irr-interest/{consumer}", Description: "The AS-SETs and ASNs one IRR consumer enforces (JSON)"})
)

// AddressGroupHistoryValueMax bounds the JSON-lines membership change history
// stored per sourced policy address-group (64 KiB).
const AddressGroupHistoryValueMax = 64 << 10

// Sourced policy address-group state keys owned by the address-group plugin
// (internal/plugins/addressgroup). The owner is their sole writer; consumers
// such as the firewall hold read-only grants on dataset, pointer, and
// generation keys. Kept in its own declaration so documentation drift checks
// read each key group separately.
var (
	KeyAddressGroupDataset    = MustRegister(KeyEntry{Pattern: "meta/address-group/data/{group}/{digest}", Description: "Sourced policy address-group raw prefix dataset keyed by its own SHA-256 (binary, digest-checked)", ValueMax: DatasetValueMax})
	KeyAddressGroupSet        = MustRegister(KeyEntry{Pattern: "meta/address-group/set/{group}", Description: "The stored dataset pointer and HTTP/DNS metadata currently enforced for one sourced policy address-group (JSON)"})
	KeyAddressGroupGeneration = MustRegister(KeyEntry{Pattern: "meta/address-group/generation", Description: "Sourced policy address-group dataset generation, raised on every pointer write or removal (4-byte counter)"})
	KeyAddressGroupDNS        = MustRegister(KeyEntry{Pattern: "meta/address-group/dns/{group}/{name}/{family}", Description: "Last-good DNS resolution answer and expiry for one name and family of a DNS-sourced policy address-group (JSON)"})
	KeyAddressGroupHistory    = MustRegister(KeyEntry{Pattern: "meta/address-group/history/{group}", Description: "Bounded JSON-lines history of membership changes for one sourced policy address-group", ValueMax: AddressGroupHistoryValueMax})
)

// Per-key value byte bounds and ListKeys prefixes for RIR delegated-extended
// statistics files persisted by the address-group plugin.
const (
	AddressGroupRIRChunkValueMax    = 256 << 10
	AddressGroupRIRManifestValueMax = 16 << 10

	AddressGroupRIRChunkPrefix    = "meta/address-group/rir/"
	AddressGroupRIRManifestPrefix = "meta/address-group/rir-current/"
)

// Owner-only RIR delegated-extended statistics chunks and active manifests
// persisted by the address-group plugin. Kept in its own declaration so
// documentation drift checks read each key group separately.
var (
	KeyAddressGroupRIRChunk    = MustRegister(KeyEntry{Pattern: "meta/address-group/rir/{registry}/{digest}/{index}", Description: "Immutable 256 KiB chunk of a validated RIR delegated-extended statistics file", ValueMax: AddressGroupRIRChunkValueMax})
	KeyAddressGroupRIRManifest = MustRegister(KeyEntry{Pattern: "meta/address-group/rir-current/{registry}", Description: "Active manifest for one RIR delegated-extended statistics file (JSON)", ValueMax: AddressGroupRIRManifestValueMax})
)

// The container image store's records (internal/plugins/container/imagestore).
// The container plugin is their only writer. An image reference holds a slash
// and a colon, and a key parameter matches one path segment, so a binding is
// keyed by the SHA-256 of the reference and holds the reference in its value.
// What an image is, how large it is and when it was fetched is in its folder
// on the data directory, never in a key, so a lost store loses the bindings
// and the generations only.
var (
	KeyContainerBinding    = MustRegister(KeyEntry{Pattern: "meta/container/binding/{reference-digest}", Description: "The image digest one container image reference is bound to, keyed by the reference's SHA-256 (JSON)"})
	KeyContainerGeneration = MustRegister(KeyEntry{Pattern: "meta/container/generation/{container}", Description: "One container's current and previous image digests and its last 20 events (JSON)"})
	KeyContainerProjectID  = MustRegister(KeyEntry{Pattern: "meta/container/project-id", Description: "The counter the next container storage project id comes from (4-byte counter)"})
)

// The container networks' address record (internal/plugins/container/network):
// one value per network, the map from each attached container's name to its
// addresses and its link slot, written whole and read tolerantly. The
// container plugin is its only writer.
var KeyContainerNetworkAddress = MustRegister(KeyEntry{Pattern: "meta/container/address/{network}", Description: "The addresses and link slots of the containers attached to one container network (JSON)"})

// KeyContainerState holds one container's persisted runtime state record
// (internal/plugins/container/state.go): state, last exit status and time,
// restart count and last cause. The container plugin is its only writer.
var KeyContainerState = MustRegister(KeyEntry{Pattern: "meta/container/state/{name}", Description: "One container's persisted runtime state, last exit status, exit time, restart count and cause (JSON)"})

// A support archive the daemon collected for a caller in another process,
// which `show data cat <key>` reads back (internal/component/support
// storeAnswer). The archive redacts secrets, as every archive does, so the
// pattern stays listable.
var KeySupportArchive = MustRegister(KeyEntry{Pattern: "support/archive/{name}", Description: "Support archive the daemon collected for a remote caller (tar.gz)"})

// Why ze last stopped itself when a plugin caused the stop, or when a
// stop-time cleanup ran late: the plugin server writes it before the stop and
// deletes it on the next clean start, and the next `ze doctor` reads it
// (internal/component/plugin/server, last_stop.go). It is new, so no earlier
// image writes or reads it.
var KeyPluginLastStop = MustRegister(KeyEntry{Pattern: "meta/plugin/last-stop", Description: "Why ze last stopped because of a plugin, or ran a stop cleanup late (JSON)"})

// The baseline of a managed client: the version hash (fleet.VersionHash) of
// the last configuration that became active from its hub. Comparing it with
// the hash of the configuration the device runs says whether the device
// changed since its hub last gave it one. An absent key is a valid state: no
// baseline was recorded yet. It sits beside the meta/managed/hub keys, because
// meta/instance/managed is a value and the store refuses a key below a value.
// It is its own declaration for the reason given above KeyCACert.
var KeyManagedBaseVersion = MustRegister(KeyEntry{Pattern: "meta/managed/base-version", Description: "Version hash of the last configuration a managed client took from its hub (absent until one is recorded)"})

// ManagedHubTrustFirstUse is the one value KeyManagedHubTrust holds: the
// managed client keeps the certificate authority its hub presents on the
// first connection, and authenticates the hub against it from then on.
const ManagedHubTrustFirstUse = "first-use"

// KeyFleetDeviceRecord holds one managed device's durable hub-side history.
var KeyFleetDeviceRecord = MustRegister(KeyEntry{Pattern: "meta/fleet/device/{name}/record", Description: "Managed device connection, fetch and acknowledgement history (JSON)"})

// Per-key value byte bounds and ListKeys prefixes for the hub-side fleet metric
// history store (internal/component/plugin/server/managed_history.go). The
// prefixes include their trailing slash because callers enumerate keys through
// storage.Storage.ListKeys, which translates directory prefixes for the store
// backend.
const (
	FleetHistoryLatestValueMax       = 16 << 10
	FleetHistoryShardValueMax        = 2 << 20
	FleetHistoryDeleteIntentValueMax = 4 << 10

	FleetHistoryLatestPrefix       = "meta/fleet/history/latest/"
	FleetHistoryShardPrefix        = "meta/fleet/history/shard/"
	FleetHistoryDeleteIntentPrefix = "meta/fleet/history/delete-intent/"
)

// Hub-side fleet metric history raw state keys. Each key family is Private and
// bounded by its ValueMax constant; the history writer enforces these limits
// before WriteKey and before decoding bytes read back from storage.
var (
	KeyFleetHistoryLatest       = MustRegister(KeyEntry{Pattern: "meta/fleet/history/latest/{name}", Description: "Latest accepted fleet metric sample observation for one managed device (JSON)", Private: true, ValueMax: FleetHistoryLatestValueMax})
	KeyFleetHistoryShard        = MustRegister(KeyEntry{Pattern: "meta/fleet/history/shard/{name}/{shard}", Description: "Bounded compressed fleet metric history shard for one managed device (binary)", Private: true, ValueMax: FleetHistoryShardValueMax})
	KeyFleetHistoryDeleteIntent = MustRegister(KeyEntry{Pattern: "meta/fleet/history/delete-intent/{name}", Description: "Durable deletion intent fencing fleet metric history writers for a forgotten device (JSON)", Private: true, ValueMax: FleetHistoryDeleteIntentValueMax})
)

// Per-key value byte bounds and ListKeys prefix for the hub-side fleet alarm
// store. FleetAlarmDevicePrefix includes its trailing slash because callers
// enumerate keys through storage.Storage.ListKeys, which translates directory
// prefixes for the store backend.
const (
	FleetAlarmDeviceValueMax = 256 << 10
	FleetAlarmHubValueMax    = 64 << 10

	FleetAlarmDevicePrefix = "meta/fleet/alarm/device/"
)

// Hub-side fleet alarm state keys. Each key family is Private and bounded by
// its ValueMax constant; the alarm writer enforces these limits before
// WriteKey and before decoding bytes read back from storage. Kept in its own
// declaration so documentation drift checks read each key group separately.
var (
	KeyFleetAlarmDevice = MustRegister(KeyEntry{Pattern: "meta/fleet/alarm/device/{name}", Description: "Managed device declaration timing, active alarms, and bounded alarm history (JSON)", Private: true, ValueMax: FleetAlarmDeviceValueMax})
	KeyFleetAlarmHub    = MustRegister(KeyEntry{Pattern: "meta/fleet/alarm/hub", Description: "Hub-scoped active alarms, occurrence sequence state, and bounded alarm history (JSON)", Private: true, ValueMax: FleetAlarmHubValueMax})
)

// Per-key value byte bounds and ListKeys prefix for the managed configuration
// SHA-1 hash chain state keys. ManagedClientChainPrefix includes its trailing
// slash because callers enumerate keys through storage.Storage.ListKeys, which
// translates directory prefixes for the store backend.
const (
	ManagedChainStateValueMax  = 4 << 10
	ManagedClientChainValueMax = 4 << 10

	ManagedClientChainPrefix = "meta/managed/client/"
)

// Persisted SHA-1 configuration hash chain state keys for managed clients and
// their hub. Both key families are Private and bounded by their ValueMax
// constants. Kept in their own declaration so documentation drift checks read
// each key group separately.
var (
	KeyManagedChainState  = MustRegister(KeyEntry{Pattern: "meta/managed/chain-state", Description: "Persisted SHA-1 configuration hash chain state for a managed client (JSON)", Private: true, ValueMax: ManagedChainStateValueMax})
	KeyManagedClientChain = MustRegister(KeyEntry{Pattern: "meta/managed/client/{name}/chain", Description: "Hub-side persisted SHA-1 configuration hash chain state for one managed client (JSON)", Private: true, ValueMax: ManagedClientChainValueMax})
)

// Per-key value byte bounds and ListKeys prefixes for the hub-side fleet audit
// log and device-side offline mode-change receipt outbox. FleetAuditPagePrefix
// and FleetAuditPrefix include their trailing slashes because callers enumerate
// keys through storage.Storage.ListKeys.
const (
	FleetAuditManifestValueMax   = 256 << 10
	FleetAuditPageValueMax       = 512 << 10
	ManagedAuditReceiptsValueMax = 1536 << 10
	ManagedAuditIntentValueMax   = 8 << 10

	FleetAuditPagePrefix = "meta/fleet/audit/page/"
	FleetAuditPrefix     = "meta/fleet/audit/"
)

// Hub-side fleet audit log and device-side receipt keys. Each key family is
// Private and bounded by its ValueMax constant; live mutation through daemon
// data-key commands is refused while the daemon runs. Kept in their own
// declaration so documentation drift checks read each key group separately.
var (
	KeyFleetAuditManifest   = MustRegister(KeyEntry{Pattern: "meta/fleet/audit/manifest", Description: "Hub fleet audit log manifest holding immutable page references, sequence bounds, and device receipt cursors (JSON)", Private: true, ValueMax: FleetAuditManifestValueMax})
	KeyFleetAuditPage       = MustRegister(KeyEntry{Pattern: "meta/fleet/audit/page/{page}", Description: "Immutable page of up to 128 hub fleet audit log entries (JSON)", Private: true, ValueMax: FleetAuditPageValueMax})
	KeyManagedAuditReceipts = MustRegister(KeyEntry{Pattern: "meta/managed/audit-receipts", Description: "Bounded device-side outbox of offline fleet mode-change audit receipts awaiting hub acknowledgement (JSON)", Private: true, ValueMax: ManagedAuditReceiptsValueMax})
	KeyManagedAuditIntent   = MustRegister(KeyEntry{Pattern: "meta/managed/audit-intent", Description: "Recoverable write intent guarding managed mode transition and audit receipt recording (JSON)", Private: true, ValueMax: ManagedAuditIntentValueMax})
)

// Per-key value byte bounds and ListKeys prefixes for the hub-side fleet task
// model store under meta/fleet/task/. Prefixes include trailing slashes
// because callers enumerate keys through storage.Storage.ListKeys.
const (
	FleetTaskMarkValueMax    = 64
	FleetTaskHeaderValueMax  = 8 << 10
	FleetTaskTargetsValueMax = 256 << 10
	FleetTaskAnswerValueMax  = 100 << 10

	FleetTaskPrefix        = "meta/fleet/task/"
	FleetTaskHeaderPrefix  = "meta/fleet/task/header/"
	FleetTaskTargetsPrefix = "meta/fleet/task/targets/"
	FleetTaskAnswerPrefix  = "meta/fleet/task/answer/"
)

// Hub-side fleet task model keys. Each key family is Private and bounded by
// its ValueMax constant; live mutation through daemon data-key commands is
// refused while the daemon runs. Kept in their own declaration so
// documentation drift checks read each key group separately.
var (
	KeyFleetTaskMark    = MustRegister(KeyEntry{Pattern: "meta/fleet/task/mark", Description: "High-water mark of reserved fleet task identifiers (JSON)", Private: true, ValueMax: FleetTaskMarkValueMax})
	KeyFleetTaskHeader  = MustRegister(KeyEntry{Pattern: "meta/fleet/task/header/{task}", Description: "Persisted header record of one fleet task (JSON)", Private: true, ValueMax: FleetTaskHeaderValueMax})
	KeyFleetTaskTargets = MustRegister(KeyEntry{Pattern: "meta/fleet/task/targets/{task}/{page}", Description: "Persisted page of up to 64 fleet task target records (JSON)", Private: true, ValueMax: FleetTaskTargetsValueMax})
	KeyFleetTaskAnswer  = MustRegister(KeyEntry{Pattern: "meta/fleet/task/answer/{task}/{target}", Description: "Persisted bounded device answer for one fleet task target (JSON)", Private: true, ValueMax: FleetTaskAnswerValueMax})
)

// IsFleetTaskProtectedKey reports whether key belongs to the hub fleet task
// store namespace that live daemon data-key mutations must refuse.
func IsFleetTaskProtectedKey(key string) bool {
	if KeyFleetTaskMark.Matches(key) {
		return true
	}
	if KeyFleetTaskHeader.Matches(key) {
		return true
	}
	if KeyFleetTaskTargets.Matches(key) {
		return true
	}
	if KeyFleetTaskAnswer.Matches(key) {
		return true
	}
	return strings.HasPrefix(key, FleetTaskPrefix)
}

// IsFleetAuditProtectedKey reports whether key belongs to the hub fleet audit
// manifest, journal pages, cursors, or device-side audit receipt namespace that
// live daemon data-key mutations must refuse.
func IsFleetAuditProtectedKey(key string) bool {
	if KeyFleetAuditManifest.Matches(key) {
		return true
	}
	if KeyFleetAuditPage.Matches(key) {
		return true
	}
	if KeyManagedAuditReceipts.Matches(key) {
		return true
	}
	if KeyManagedAuditIntent.Matches(key) {
		return true
	}
	return strings.HasPrefix(key, FleetAuditPrefix)
}

// KeyIfaceOriginalMAC holds boot-scoped pre-override MAC addresses for devices
// whose backend reports no permanent hardware address (IFLA_PERM_ADDRESS),
// such as Linux veths and VPP interfaces. Kept in its own declaration so
// documentation drift checks isolate this key from other groups.
var KeyIfaceOriginalMAC = MustRegister(KeyEntry{
	Pattern:     "meta/iface/original-mac",
	Description: "Boot-scoped pre-override MAC addresses for devices without IFLA_PERM_ADDRESS (JSON)",
})

// KeyIfaceOriginalMTU holds the MTU each device had before Ze first changed it,
// scoped to one kernel boot. It has its own declaration for the reason
// KeyIfaceOriginalMAC has.
var KeyIfaceOriginalMTU = MustRegister(KeyEntry{
	Pattern:     "meta/iface/original-mtu",
	Description: "Boot-scoped MTU each device had before Ze changed it (JSON)",
})

// KeyIfaceOpenWindow holds what the commits of an open confirmed-commit window
// took over from the operating system, scoped to one kernel boot. It has its own
// declaration for the reason KeyIfaceOriginalMAC has.
var KeyIfaceOpenWindow = MustRegister(KeyEntry{
	Pattern:     "meta/iface/open-window",
	Description: "Boot-scoped state of the interfaces before an open confirmed commit (JSON)",
})

// KeyManagedFirstStartDNS holds the DNS server specification(s) stored at
// provisioning time (ze init --managed or appliance assembly) so a managed
// client whose hub is written as a hostname can resolve it during its first
// configuration fetch. Once the first configuration is fetched and the daemon
// starts, this key is no longer consulted. Kept in its own declaration so
// documentation drift checks isolate it from other key groups.
var KeyManagedFirstStartDNS = MustRegister(KeyEntry{
	Pattern:     "meta/managed/hub/dns-server",
	Description: "DNS server(s) a managed client uses on its first start before it holds a configuration, written by ze init --managed",
})

// Per-instance self-signed HTTPS certificate and private key for web and
// looking-glass listeners in a named network instance. Default-instance
// listeners continue to use KeyWebCert and KeyWebKey so existing stores keep
// their certificate unchanged. Kept in its own declaration so documentation
// drift checks isolate this key pair from other groups.
var (
	KeyWebInstanceCert = MustRegister(KeyEntry{Pattern: "meta/web/instance/{instance}/cert", Description: "HTTPS certificate for a named network instance (PEM)", Private: true})
	KeyWebInstanceKey  = MustRegister(KeyEntry{Pattern: "meta/web/instance/{instance}/key", Description: "HTTPS private key for a named network instance (PEM)", Private: true})
)

// FleetSavedFiltersValueMax bounds one account's saved devices table filter
// list (up to fleetui.SavedFiltersMax entries serialized as versioned JSON).
const FleetSavedFiltersValueMax = 64 << 10

// KeyFleetSavedFilters holds the fleet web interface saved filters of one
// authenticated account (internal/component/web/fleetui/estate). Kept in its
// own declaration so documentation drift checks isolate it from other keys.
var KeyFleetSavedFilters = MustRegister(KeyEntry{
	Pattern:     "meta/fleet/saved-filters/{account}",
	Description: "Per-account saved devices table filters for the fleet web interface (JSON)",
	Private:     true,
	ValueMax:    FleetSavedFiltersValueMax,
})
