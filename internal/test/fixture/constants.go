// Design: docs/architecture/testing/ci-format.md -- the compiled fixture API
// Detail: one constant for each string literal this package repeats, named for
// the value it carries rather than for its Go type.
// Detail: a literal that means two unrelated things here gets one constant for
// each meaning, so the text repeats and the names do not. Each such constant
// states its meaning on its own line.
// Related: fixture.go holds the shared fixture helpers.

package fixture

import (
	"github.com/ze-software/ze/internal/core/family"
	repofeaturetags "github.com/ze-software/ze/internal/le/repo/featuretags"
)

// Command words and fields several le fixtures share.
const (
	areaSpec                = "spec"
	containerAuthentication = "authentication" // The system authentication config container.
	containerCapability     = "capability"     // The BGP peer session capability config container.
	containerConnection     = "connection"     // The BGP peer config container of the local and remote endpoints.
	containerLookingGlass   = "looking-glass"  // The looking glass listener's config container.
	dottedPathRouterID      = "bgp.router-id"  // The legacy dotted path refused by REST and gRPC config sessions.
	fieldDryRun             = "dry-run"
	flagJSON                = "--json"
	leafBackend             = "backend"        // The interface/firewall backend config leaf.
	leafName                = "name"           // The key leaf of a YANG list keyed by name, as a gNMI path element names it.
	leafNSSAPropagate       = "nssa-propagate" // The OSPF redistribute nssa-propagate config leaf.
	leafPort                = "port"           // The config leaf that carries a listener or peer port.
	leafTarget              = "target"         // The acme-monitor leaf the external YANG fixture plugin's module defines.
	mockRadius              = "radius"         // The le mock server selector.
	namespaceSystem         = "system"         // The top-level system config container.
	programZeLe             = "ze le"
	sourceRadius            = "radius" // The authentication source recorded after a RADIUS login.
)

// Environment variables and build tags.
const (
	binaryLE             = "le"
	buildTagLE           = repofeaturetags.LEBase
	envCGOEnabled        = "CGO_ENABLED"
	envCLIFormat         = "ze.cli.format"
	envConfigDir         = "ZE_CONFIG_DIR"
	envConfigDirDotted   = "ze.config.dir"
	envGitAuthorDate     = "GIT_AUTHOR_DATE"
	envGitAuthorEmail    = "GIT_AUTHOR_EMAIL"
	envGitAuthorName     = "GIT_AUTHOR_NAME"
	envGitCommitDate     = "GIT_COMMITTER_DATE"
	envGitCommitEmail    = "GIT_COMMITTER_EMAIL"
	envGitCommitName     = "GIT_COMMITTER_NAME"
	envGitConfigGlobal   = "GIT_CONFIG_GLOBAL"
	envGitConfigSystem   = "GIT_CONFIG_NOSYSTEM"
	envGoCache           = "GOCACHE"
	envHome              = "HOME"
	envLEBuildName       = "ZE_LE_BUILD_NAME"
	envLogBFD            = "ze.log.bfd"
	envLogBGP            = "ze.log.bgp"
	envLogFIBVPP         = "ze.log.fib.vpp"
	envLogHub            = "ze.log.hub"
	envLogInterface      = "ze.log.interface"
	envLogVPP            = "ze.log.vpp"
	envNoColor           = "NO_COLOR"
	envPath              = "PATH"
	envReadyFile         = "ZE_READY_FILE"
	envRepoRoot          = "ZE_REPO_ROOT"
	envSSHEphemeral      = "ZE_SSH_EPHEMERAL"
	envSSHHost           = "ZE_SSH_HOST"
	envSSHPassword       = "ZE_SSH_PASSWORD"
	envSSHPasswordDotted = "ze.ssh.password" // The dotted spelling of envSSHPassword, as env.Get reads it.
	envSSHPort           = "ZE_SSH_PORT"
	envSSHUsername       = "ZE_SSH_USERNAME"
	envTerm              = "TERM"
	envTestBGPPort       = "ze_test_bgp_port"
	envTypeString        = "string" // The value type an env.EnvEntry declares.
	envXDGRuntimeDir     = "XDG_RUNTIME_DIR"
	// termXterm is the TERM value a fixture gives a child that drives a
	// terminal: one whose line editor runs, so a key such as Tab reaches it.
	termXterm = "xterm"
)

// The address families these fixtures drive, in the registry's own words.
// family.MustRegister composed each name from its AFI and SAFI parts
// (internal/core/family/registry.go), so a fixture never spells one itself.
// The two multicast families are those the RFC 5838 multicast address
// families of OSPFv3 install into.
var (
	familyIPv4Unicast   = family.IPv4Unicast.String()
	familyIPv6Unicast   = family.IPv6Unicast.String()
	familyIPv4Multicast = family.IPv4Multicast.String()
	familyIPv6Multicast = family.IPv6Multicast.String()
)

const familyL2VPNEVPN = "l2vpn/evpn"

// Addresses, prefixes, ports and other network identities.
const (
	addrLoopback       = "127.0.0.1"
	envLogBGPGR        = "ze.log.bgp.gr"
	cmdRequestShutdown = "request shutdown"
	signalTermName     = "SIGTERM"
	// addrLGPeerFirst and addrLGPeerSecond are the pseudo-peers the looking
	// glass scenarios inject routes under; injectRoute09 makes each route's
	// next hop its peer.
	addrLGPeerFirst  = "10.0.1.1"
	addrLGPeerSecond = "10.0.1.2"
	// prefixTen8, prefixTen1Of16 and prefixDefaultIPv4 are the nested IPv4
	// prefixes the LLGR and covering-lookup scenarios contest and look up.
	prefixTen8        = "10.0.0.0/8"
	prefixTen1Of16    = "10.1.0.0/16"
	prefixDefaultIPv4 = "0.0.0.0/0"
	// prefix30First is the first prefix the AS path search scenario injects.
	prefix30First = "10.30.1.0/24"
	// prefix192Short is the short covering prefix the covering-lookup scenario
	// looks up beside 192.0.0.0/24, whose text starts the same way.
	prefix192Short = "192.0.0.0/2"
	// prefix72First is the first prefix the 10.72 policy and reload
	// scenarios announce.
	prefix72First = "10.72.1.0/24"
	// prefix82First is the first prefix the RFC 8212 policy scenario
	// announces.
	prefix82First              = "10.82.1.0/24"
	addrLoopbackSecond         = "127.0.0.2"
	addrLoopbackThird          = "127.0.0.3"
	addrLoopbackV6             = "::1"
	addrPeerOne                = "10.0.0.1"
	addrPeerTwo                = "10.0.0.2"
	addrPeerThree              = "10.0.0.3"
	addrTestNet1First          = "192.0.2.1"
	addrTestNet1Second         = "192.0.2.2"
	addrTestNet2Nexthop        = "198.51.100.162"
	addrTestNet3Nine           = "203.0.113.9"
	deviceBestFixture          = "best-fixture0" // The interface the next-hop covers of the best-path scenarios name.
	distanceKeyIBGP            = "ibgp"          // The rib distance a routing participant declares to apply at the iBGP distance.
	hostnamePyPeer             = "py-peer"
	metricPeerSessionsUp       = "ze_peer_sessions_established_total"
	metricPeerStateTransitions = "ze_peer_state_transitions_total"
	metricPoolUsedRatio        = "ze_bgp_pool_used_ratio"
	metricWireBytesReceived    = "ze_wire_bytes_received_total"
	metricWireBytesSent        = "ze_wire_bytes_sent_total"
	peerNameOne                = "peer1"
	peerNameSource             = "source" // The configured BGP peer a scenario sends its routes from.
	portL2TP                   = "1701"
	prefixTestNet1             = "192.0.2.0/24" // RFC 5737 TEST-NET-1.
	prefixTestNet2             = "198.51.100.0/24"
	prefixTestNet3             = "203.0.113.0/24" // RFC 5737 TEST-NET-3.
	prefixTenNinetyNine        = "10.99.0.0/24"
	prefixTenOne               = "10.1.0.0/24"
	prefixTenTwenty            = "10.20.0.0/24"
	prefixTenZero              = "10.0.0.0/24"
	suffixHostV4               = "/32"  // Appended to an IPv4 address, the prefix of that host alone.
	suffixHostV6               = "/128" // Appended to an IPv6 address, the prefix of that host alone.
)

// Plugin dispatch statuses, event kinds and payload field keys.
const (
	codeDoctorTestCacheDown  = "doctor-test-cache-down"
	decoderKindEnd           = "end"
	decoderKindNay           = "nay"
	decoderKindTop           = "top" // The kind of a decoded line.
	directionExport          = "export"
	directionLocal           = "local"
	directionReceived        = "received"
	directionRemote          = "remote"
	serverSegment            = "server"
	redistributeSegment      = "redistribute"
	directionSent            = "sent"
	eventActionDel           = "del"    // The action of an update event's NLRI entry that withdraws it.
	eventSignal              = "signal" // The event kind a plugin subscribes to, and the message type it arrives as.
	eventState               = "state"  // The event kind a plugin subscribes to.
	eventUpdate              = "update" // The event kind a plugin subscribes to.
	fieldASN                 = "asn"    // A peer row's AS number, and the `| limit` key that selects by it.
	fieldASPath              = "as-path"
	fieldAddress             = "address"    // The peer address field in a payload.
	fieldAnnounce            = "announce"   // The summary-format NLRI flag for a legacy announcement.
	fieldArguments           = "arguments"  // The arguments object of an MCP tools/call request.
	fieldAttributes          = "attributes" // The path-attribute object of a route row.
	fieldChecks              = "checks"
	fieldCommand             = "command" // The field in a payload or a query.
	fieldCommands            = "commands"
	fieldEvidence            = "evidence" // The RFC check report field.
	fieldCommunity           = "community"
	fieldContainer           = "container"
	fieldContent             = "content"
	fieldCount               = "count" // The field in a payload.
	fieldEntries             = "entries"
	fieldError               = "error" // The field that carries the message in a payload.
	fieldErrors              = "errors"
	fieldFamily              = "family"
	fieldFamilyNegotiated    = "family-negotiated" // A peer row's flag, written only under `| limit family`.
	fieldFile                = "file"
	fieldFiles               = "files"
	fieldFix                 = "fix"
	fieldFlapCount           = "flap-count"
	fieldImage               = "image"
	fieldInput               = "input" // The field in a payload.
	fieldKind                = "kind"
	fieldLastError           = "last-error"
	fieldLeaf                = "leaf"
	fieldLimit               = "limit" // The route limit an L2TP route-overflow diagnostic reports.
	fieldLocalAS             = "local-as"
	fieldLocalIP             = "local-ip"
	fieldLocalPreference     = "local-preference" // The LOCAL_PREF field name in the filter protocol.
	fieldMED                 = "med"              // The MED attribute name in the filter and catalog protocols.
	fieldMessage             = "message"
	fieldMode                = "mode"
	fieldOrigin              = "origin" // The ORIGIN field name in the filter protocol.
	fieldName                = "name"   // The field in a payload.
	fieldPackages            = "packages"
	fieldParams              = "params" // The parameters member of a JSON-RPC or REST request body.
	fieldPassed              = "passed"
	fieldPath                = "path"
	fieldPeer                = "peer"  // The field in a payload.
	fieldPeers               = "peers" // The field in a payload.
	fieldPeersConfigured     = "peers-configured"
	fieldPeersEstablished    = "peers-established"
	fieldPeersNotEstablished = "peers-not-established"
	fieldReady               = "ready"
	fieldRecord              = "record" // The rejected answer's record number.
	fieldRerun               = "rerun"
	fieldResult              = "result" // The field in a dispatch answer.
	fieldRouterID            = "router-id"
	fieldRoutesAccepted      = "routes-accepted" // A peer row's post-import-policy route count.
	fieldRoutesReceived      = "routes-received" // A peer row's pre-import-policy route count, the session's.
	// The speaker figures bare `show bgp` answers beside its "peers" rows.
	fieldTableVersion            = "table-version"
	fieldRIBEntries              = "rib-entries"
	fieldRIBRecordBytes          = "rib-record-bytes"
	fieldPeerRecordBytes         = "peer-record-bytes"
	fieldPeerOutgoingBufferBytes = "peer-outgoing-buffer-bytes"
	fieldRows                    = "rows"
	fieldSessionID               = "session-id" // The L2TP session identifier in a payload or a diagnostic argument.
	fieldSeverity                = "severity"   // The severity field of a diagnostic, a doctor check or a finding.
	fieldSessions                = "sessions"   // The L2TP sessions field of an answer or of a tunnel row.
	fieldShared                  = "shared"     // The `le build gosum` answer key counting the entries the root module also holds.
	fieldSource                  = "source"     // The field in a payload.
	fieldStage                   = "stage"
	fieldState                   = "state" // State in a command answer or event payload.
	fieldPeerState               = "peer-state"
	fieldStatus                  = "status"
	fieldTimeout                 = "timeout"
	fieldTop                     = "top" // The field in a payload.
	fieldTotals                  = "totals"
	fieldTree                    = "tree" // The checkout path in an evidence report.
	fieldTunnelID                = "tunnel-id"
	fieldTunnels                 = "tunnels" // The tunnels field of an L2TP or an MTU answer.
	fieldType                    = "type"    // The field in a payload.
	fieldUpdated                 = "updated" // The field in a payload.
	fieldVRPCount                = "vrp-count"
	fieldValue                   = "value"
	fieldVersion                 = "version" // The field in a payload.
	fieldWarnings                = "warnings"
	fieldWritten                 = "written"
	bgpStateEstablished          = "ESTABLISHED" // The spelling used by an FSM transition event.
	linkStateDown                = "down"
	messageTypeUpdateRPKI        = "update-rpki"
	namespaceBGP                 = "bgp"
	namespaceL2TP                = "l2tp" // The event namespace an L2TP observer subscribes to.
	outcomeFailed                = "failed"
	outcomeRefused               = "refused" // The .ci word that selects a probe's refused case.
	outcomeSuccess               = "success"
	severityError                = "error" // The severity of a diagnostic entry.
	severityWarning              = "warning"
	sourceCommand                = "command" // The origin recorded for a config node.
	sourceConfig                 = "config"  // The origin recorded for a config node.
	sourceGroup                  = "group"   // The origin recorded for a config node.
	sourcePeer                   = "peer"    // The origin recorded for a config node.
	stateActive                  = "active"
	stateEstablished             = "established"
	stateIdle                    = "idle"
	stateNotSynchronized         = "not-synchronized"
	stateOpenConfirm             = "openconfirm"
	statePassive                 = "passive" // The BGP peer lifecycle while waiting for an incoming connection.
	statusCommitted              = "committed"
	statusDone                   = "done"
	statusError                  = "error" // The status a dispatch returns.
	statusStale                  = "stale"
	statusUpdated                = "updated" // The status a config write returns.
	// stepLocalPreference is the best-path selection step a higher LOCAL_PREF
	// decides, as the "step" key of a best-path decision step names it.
	stepLocalPreference = "local-preference"
	verdictInvalid      = "invalid"
	verdictPass         = "pass"
	verdictValid        = "valid"
)

// Table columns, render operators, pipe operators and answer shapes.
const (
	aliasCPU                 = "cpu"          // A pipe alias show host registers in init().
	aliasPeers               = "peers"        // The section heading of the peer rows.
	aliasSummary             = "summary"      // The name of a declared pipe alias.
	columnAddress            = "address"      // The column in a rendered table.
	columnCapabilities       = "capabilities" // The negotiated-capabilities column of a BGP peer row.
	columnConnectionsDropped = "connections-dropped"
	columnDescription        = "description" // The configured-description column of a BGP peer row.
	columnDomain             = "domain"
	columnEORSent            = "eor-sent"
	columnGroup              = "group"    // The column in a rendered table.
	columnHostname           = "hostname" // The peer FQDN capability's host name column.
	columnKeepalivesReceived = "keepalives-received"
	columnNextRetry          = "next-retry"
	columnReasonDetail       = "reason-detail"
	columnStateReason        = "state-reason"
	columnName               = "name" // The column in a rendered table.
	columnNextHop            = "next-hop"
	columnOrigin             = "origin" // The BGP origin column of a route row.
	columnPort               = "port"   // The cache port column of a `show bgp rpki` row.
	columnPrefix             = "prefix"
	columnRemoteAS           = "remote-as"
	columnReceive            = "receive"    // The direction column of a paths-limit table.
	columnSend               = "send"       // The direction column of a paths-limit table.
	columnSource             = "source"     // The source column of a `show rib rpf` row.
	columnState              = "state"      // The column in a rendered table.
	columnStatistics         = "statistics" // The statistics column of a BGP peer row.
	columnUpdatesSent        = "updates-sent"
	columnUptime             = "uptime"
	headerContentType        = "Content-Type"
	encodingJSON             = "json" // The event encoding a plugin or the ExaBGP bridge asks for.
	mediaTypeJSON            = "application/json"
	pemCertificate           = "CERTIFICATE"
	pipeCapabilities         = "capabilities" // The pipe operator that shows a BGP peer's negotiated capabilities.
	pipeCommand              = "pipe"         // The standalone pipe command.
	pipeClassData            = "data"         // The published class of a pipe operator (command.ClassData).
	pipeClassGlobal          = "global"       // The published class of a pipe operator (command.ClassGlobal).
	pipeClassStream          = "stream"       // The published class of a pipe operator (command.ClassStream).
	pipeCount                = "count"        // The pipe operator.
	pipeExtensive            = "extensive"
	pipeFirst                = "first"   // The pipe operator.
	pipeHistory              = "history" // The pipe operator.
	pipeLimit                = "limit"   // The pipe operator that keeps the rows a key matches.
	pipeOrigin               = "origin"
	pipeResolve              = "resolve"
	pipeStatistics           = "statistics" // The pipe operator that shows a BGP peer's statistics.
)

// Render operators and answer shapes.
const (
	renderJSON       = "json"
	renderRaw        = "raw"
	renderTable      = "table" // The pipe operator and the answer shape.
	renderText       = "text"
	renderYAML       = "yaml"
	shapeDoc         = "doc"
	shapeIPAddress   = "IP address"
	shapeMap         = "map"
	shapeOneDocument = "one document"
	shapeTab         = "tab"
)

// Command words and whole commands, for ze, ip, nftables and the shell.
const (
	argAdd                       = "add"
	argCommand                   = "command" // The command keyword.
	argCommit                    = "commit"  // The git subcommand, and the `le` area of the same name.
	argConfig                    = "config"  // The git subcommand.
	argData                      = "data"    // The ze subcommand that reads and writes the store.
	argDel                       = "del"     // The ip subcommand verb that removes, beside argAdd.
	argEdit                      = "edit"    // The ze config subcommand that opens the editor.
	argHistory                   = "history" // The ze config subcommand that lists archived revisions.
	argInit                      = "init"
	argInterface                 = "interface"
	argName                      = "name"   // The command keyword.
	argPlugin                    = "plugin" // The ze subcommand word that addresses a plugin, as in `ze plugin <name>`.
	argQuiet                     = "--quiet"
	argShow                      = "show"
	argStart                     = "start"   // The ze subcommand that starts the daemon, as in `ze start <config>`.
	argSubject                   = "subject" // The `le commit create` keyword the subject line follows.
	argType                      = "type"    // The command keyword.
	cmdAnnounceFirstPrefix       = "update text nhop 101.1.101.1 nlri add 1.1.0.0/24"
	cmdDocIndex                  = "doc index"
	cmdRIBInject                 = "request bgp rib inject " // Followed by the peer, the family and the route.
	cmdShowBGP                   = "show bgp peer"           // The BGP peer rows, a list with no speaker figures.
	cmdShowBGPData               = "show bgp"                // The whole BGP data: speaker figures and every peer row under "peers".
	cmdShowHost                  = "show host"
	cmdShowBGPRIB                = "show rib | limit protocol bgp"
	cmdShowBGPRIBReceived        = "show rib | limit protocol bgp | received"
	cmdShowBGPRIBReceivedCount   = "show rib | limit protocol bgp | received | count"
	cmdShowBGPRPKIStatus         = "show bgp rpki | status"
	cmdShowBGPUpdateDelay        = "show bgp update-delay"
	cmdShowDoctor                = "show doctor"
	cmdShowErrors                = "show errors"
	cmdShowNsaliasCounters       = "show nsalias counters"
	cmdShowPipealiasCounters     = "show pipealias counters"
	cmdShowPipehelpCounters      = "show pipehelp counters"
	cmdShowRIBISIS               = "show rib isis"   // IS-IS's SPF result, answered by the isis provider of show rib.
	cmdShowShapeTypo             = "show shape typo" // The command the shape-typo case declares.
	cmdShowTestCompletionHidden  = "show test-completion hidden"
	cmdShowTestCompletionVisible = "show test-completion visible"
	cmdShowTestTwoTextsBoth      = "show test-twotexts both"
	cmdShowTestTwoTextsSummary   = "show test-twotexts summary"
	cmdShowVersion               = "show version"
	cmdWatchdogAnnounceDNSR      = "request bgp watchdog announce dnsr"
	cmdWatchdogWithdrawDNSR      = "request bgp watchdog withdraw dnsr"
	flagFragment                 = "--fragment"
	flagHelp                     = "--help"
	ipObjectAddress              = "address" // The ip object being configured.
	ipObjectLink                 = "link"
	ipObjectRoute                = "route" // The ip object being configured.
	ipTypeDummy                  = "dummy"
	ipWordDev                    = "dev"
	ipWordMetric                 = "metric"
	ipWordProto                  = "proto"
	ipWordSet                    = "set"
	ipWordVia                    = "via"
	nftChain                     = "chain"
	nftChainFlowspecForward      = "flowspec-fwd"
	nftChainForward              = "forward"
	nftChainInput                = "input" // The nftables chain.
	nftFamilyInet                = "inet"
	nftForwardHookSpec           = "{ type filter hook forward priority -1 ; policy accept ; }"
	nftMatchDestination          = "daddr"
	nftRule                      = "rule"
	nftTable                     = "table" // The nftables object.
	nftTableAnomalyShape         = "anomaly-shape"
	nftTableFlowspec             = "flowspec"
	nftTableSurfprotect          = "surfprotect"
	nftVerdictAccept             = "accept" // The nftables verdict.
	nftVerdictDrop               = "drop"
	programQEMUAArch64           = "qemu-system-aarch64"
	programQEMUX8664             = "qemu-system-x86_64"
	programSSH                   = "ssh"
	programQEMU                  = "qemu" // The emulator program a fake records.
	xfrmWordSource               = "src"  // The ip xfrm output column.
)

// le areas, actions, checks and gates.
const (
	actionAccept                  = "accept" // The policy decision recorded for a route.
	actionCheck                   = "check"
	actionCreate                  = "create"
	actionDeny                    = "deny" // The policy final disposition refusing routes.
	actionL2TPTest                = "l2tp"
	actionPayloadReport           = "report payload"
	actionPlanned                 = "planned"
	actionRecord                  = "record" // The le action that records evidence.
	actionReject                  = "reject"
	actionReleaseCandidate        = "release-candidate"
	actionReload                  = "reload"
	actionReport                  = "report"
	actionRouterReport            = "report router"
	actionRun                     = "run"
	actionSelftest                = "selftest"
	actionStart                   = "start"
	actionUpdate                  = "update" // The le action verb.
	actionVPPHugepagesTest        = "vpp-hugepages"
	actionVPPIfaceTest            = "vpp-iface"
	actionVPPTest                 = "vpp"
	actionWithdraw                = "withdraw" // The import dry-run verdict that withdraws the peer's earlier route.
	areaCLI                       = "cli"
	areaDeployment                = "test deployment"
	areaDigest                    = "ai digest"
	areaAIRules                   = "ai rules"
	areaEvidence                  = "verify evidence"
	areaQEMU                      = "test qemu" // The le area.
	areaRepository                = "repo"
	areaRFC                       = "rfc" // The le RFC command area.
	areaRules                     = "rules"
	areaTest                      = "test" // The le test area.
	areaTier                      = "arch tier"
	checkCIDispatch               = "cli dispatch"
	checkCLIGrammar               = "cli grammar"
	checkCommandOwnership         = "cli ownership"
	checkConfigClaims             = "config claims"
	checkConfigCoercion           = "config coercion"
	checkDashStdio                = "cli stdio"
	checkDocWiring                = "doc wiring"
	checkFSPersistence            = "arch fs-persistence"
	checkGoVersion                = "go version-pin"
	checkIfaceResolution          = "arch iface-resolution"
	checkPluginBoundary           = "plugin boundary"
	checkPortDefaults             = "config ports"
	checkRepoCompiles             = "repo compiles"
	checkRepositoryTree           = "tree" // The repo check subject.
	checkStaticcheckFeatureMatrix = "go staticcheck"
	checkTestSensitivity          = "test sensitivity"
	checkYANGLeafMentions         = "config unread-leaves"
	gateGokrazyGosum              = "build gosum"
	gateProtocolSkeleton          = "rfc skeletons"
)

// Files, paths and expected text.
const (
	contentCoreFeatureGate          = "ze_core\n"
	contentEmptyMain                = "package main\n\nfunc main() {}\n"
	contentFeatureGate              = "fixture\n"
	contentGitIgnoreTmp             = "tmp/\n"
	contentHistoryObject            = "history" // The bytes of the archived object a store's history entry digests.
	contentKernelImage              = "kernel"  // The bytes of a fake kernel image.
	descriptionCountersAlone        = "The counters alone"
	dirBuilder                      = "builder"
	dirCommon                       = "common"
	dirInternal                     = "internal" // The repository's internal/ directory.
	dirKernel                       = "kernel"   // The kernel directory under deploy/ and build/.
	dirOut                          = "out"
	dirPlan                         = "plan"
	dirRuntime                      = "runtime" // The runtime directory under a client's home.
	dirSource                       = "src"     // The kernel source directory.
	valueNone                       = "none"
	expansionVRPCount               = "select kind vrp-count"
	fileBGPConf                     = "ze-bgp.conf"
	fileConfig2Conf                 = "config2.conf"
	fileCoreMD                      = "CORE.md"
	fileDaemonPID                   = "daemon.pid"
	fileDaemonReady                 = "daemon.ready"
	fileDatabaseZefs                = "database.zefs" // The zefs blob a storage scenario writes or refuses.
	fileFeatureGates                = "feature-gates.txt"
	fileGitIgnore                   = ".gitignore"
	fileGoMod                       = "go.mod"
	fileHubConf                     = "hub.conf"
	fileSampleGo                    = "sample.go"
	fileTriggersMD                  = "TRIGGERS.md"
	fileZeMain                      = "cmd/ze/main.go"
	gitBranchMain                   = "main" // The branch a scratch repository pushes.
	gitCommitNoSign                 = "commit.gpgsign=false"
	gitFixtureEmail                 = "fixture@example.invalid"
	gitFixtureName                  = "Fixture"
	gitFixtureTimestamp             = "2000-01-02T12:00:00Z"
	gitInitFixtureBranch            = "--initial-branch=fixture"
	gitInitNoTemplate               = "--template="
	gitRemoteOrigin                 = "origin" // The git remote name, not the BGP attribute.
	logBFDConfigured                = "bfd plugin configured"
	logBFDPinnedSessionCreated      = "bfd pinned session created"
	logBFDRunning                   = "bfd plugin running"
	logBFDSessionOpenedForPeer      = "bfd session opened for peer"
	logBFDStarting                  = "bfd plugin starting"
	logLevelDebug                   = "debug"
	logLevelInfo                    = "info"
	logLevelWarn                    = "warn"
	pathEFIConsoleConfig            = "deploy/kernel/builder/common/efi-console.config"
	pathGokrazyKernel               = "deploy/kernel/runtime"
	pathGokrazyKernelConfig         = "deploy/kernel/runtime/kernel.config"
	pathGokrazyRuntimeConfig        = "deploy/kernel/runtime/runtime.config"
	pathInstallerKernel             = "deploy/kernel/installer"
	pathInstallerKernelConfig       = "deploy/kernel/installer/kernel.config"
	pathKernelBuilder               = "deploy/kernel/builder"
	pathKernelBuilderCommon         = "deploy/kernel/builder/common"
	pathKernelBuilderPackage        = "internal/appliance/kernelbuilder"
	textRPKIDirectionReceived       = "rpki direction received"
	textUpdateRPKIDirectionReceived = "update-rpki direction received"
	textUnknownCommand              = "unknown command" // The error a dispatcher answers for a command nothing registered.
	wordWrites                      = "writes"
	wordLint                        = "lint"
	wordStatus                      = "status" // The run-to-file keyword that names the file the exit status goes to.
)

// Scenario, plugin, profile, mode and case names.
const (
	archAMD64                  = "amd64"
	archARM64                  = "arm64"
	backendKernel              = "kernel" // The kernel dataplane backend.
	builderDocker              = "docker"
	builderQEMU                = "qemu" // The kernel builder.
	caseNamePipeAliasThief     = "pipe-alias-thief"
	caseNameShapeTypo          = "shape-typo"
	filterNameFirst            = "first"   // The name of a declared filter.
	goroutineModeBlocked       = "blocked" // The mode of a goroutine that `show system goroutines` reports.
	groupDyn                   = "dyn"
	modeAuthPool               = "auth-pool"
	modeBoth                   = "both"
	modeDecode                 = "decode"
	modeJobAdmitsShared        = "shared" // The ui/le-job-admits helper mode that holds a shared run open.
	modeStopCCN                = "stopccn"
	nameNoSuchInterface        = "no-such-interface"
	nameUnspecified            = "unspecified" // The name a fixture's kind enum gives its zero value.
	peerTypeExternal           = "external"    // The peer-type of an eBGP peer.
	peerTypeInternal           = "internal"    // The peer-type of an iBGP peer.
	pluginModeExternal         = "external"    // A plugin that runs as a forked process.
	pluginModeInternal         = "internal"    // A plugin that runs as a goroutine in the daemon.
	pluginNameAddRemove        = "add-remove"
	pluginNameDeliveryGraph    = "delivery-graph-test" // The plugin whose bus delivery graph the plugin fixtures observe.
	profileFast                = "fast"
	profileHeap                = "heap" // The pprof heap profile type.
	profileQEMU                = "qemu" // The kernel profile.
	profileResidential         = "residential"
	scenarioCLIReadsMetaKeys   = "cli-reads-meta-keys"
	scenarioClientBackupStart  = "client-backup-start"
	scenarioClientCachedBoot   = "client-cached-boot"
	scenarioClientFirstBoot    = "client-first-boot"
	scenarioClientReconnect    = "client-reconnect"
	scenarioConfigChangeNotify = "config-change-notify"
	scenarioInitManagedKey     = "init-managed-key"
	scriptStepReload           = "reload"  // The script step that reloads the daemon's configuration.
	setNameBlocked             = "blocked" // The name of a firewall set a refusal case declares.
	sectionPlugins             = "plugins"
	targetInstaller            = "installer"
	targetRuntime              = "runtime"
	versionKernel711           = "7.1.1"
)

// Plain values a fixture compares against.
const (
	valueAlways       = "always"
	valueFalse        = "false"
	valueHundred      = "100"
	valueRedacted     = "<set>"
	valueSecret       = "secret"
	valueTestPassword = "testpass"
	valueTestUser     = "admin"
	valueTrue         = "true"
	valueUnknown      = "unknown"
	valueYes          = "yes"
)

// HTTP header names, PEM block types, peer summary headings and other words
// several fixtures share, each with one meaning.
const (
	bearerSecret           = "Bearer secret" // The Authorization value of the API token "secret" the fixtures configure.
	formFieldPassword      = "password"      // The password field of a web or looking glass login form.
	formFieldUsername      = "username"      // The username field of a web or looking glass login form.
	headerAuthorization    = "Authorization"
	headerCookie           = "Cookie"
	headerHXRequest        = "HX-Request"
	logZeRunning           = "Ze running" // The log line a daemon prints once it serves.
	pemPrivateKey          = "PRIVATE KEY"
	protocolTCP            = "tcp"     // The transport protocol, as a network name, an nftables or tcpdump word, or a transport word.
	protocolUDP            = "udp"     // The transport protocol, as a network name or a transport word.
	reloadOutcomeApplied   = "applied" // The last-outcome of a reload the daemon applied.
	serviceGRPC            = "gRPC"    // The gRPC listener, as a readiness wait names it.
	serviceREST            = "REST"    // The REST listener, as a readiness wait names it.
	serviceWeb             = "web"     // The web listener, as a readiness wait and a listener migration name it.
	summaryHeadingPeer     = "Peer"    // Also heads the peer column of the looking glass route table.
	summaryHeadingRemoteAS = "Remote AS"
	summaryHeadingState    = "State"
)
