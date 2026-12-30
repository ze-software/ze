// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/component/bgp/reactor.
// Design: docs/architecture/core-design.md -- the default for a shared router-id

package reactor

import (
	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/bgp/rib"
	"github.com/ze-software/ze/internal/core/bgp/configop"
	"github.com/ze-software/ze/internal/core/bgp/doctorcode"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

const (
	codeDoctorBGPTombstoneIncomplete = "doctor-bgp-tombstone-incomplete"
	// CodeDoctorBGPMD5 identifies a configured TCP MD5 key on a host that cannot use it.
	CodeDoctorBGPMD5                     = "doctor-bgp-md5"
	codeDoctorBGPPeerNotReading          = "doctor-bgp-peer-not-reading"
	codeDoctorBGPWritePathHeld           = "doctor-bgp-write-path-held"
	codeDoctorBGPASZeroOutbound          = "doctor-bgp-as-zero-outbound"
	codeDoctorBGPBFDUnavailable          = "doctor-bgp-bfd-unavailable"
	CodeDoctorBGPDefaultOriginateNotSent = "doctor-bgp-default-originate-not-sent"
	codeDoctorBGPRouteNotSent            = rib.CodeDoctorRouteNotSent
	codeDoctorBGPCachePressure           = "doctor-bgp-cache-pressure"
	codeDoctorBGPMalformedFromPeer       = doctorcode.MalformedFromPeer
	// CodeDoctorBGPGRMarker identifies a failure reserving, preparing or consuming the
	// local graceful-restart marker.
	CodeDoctorBGPGRMarker        = doctorcode.GRMarker
	codeDoctorBGPDrainIncomplete = "doctor-bgp-drain-incomplete"
	codeDoctorBGPPeerCongested   = "doctor-bgp-peer-congested"
	// CodeDoctorBGPRFC8212NoPolicy is the doctor diagnostic code "doctor-bgp-rfc8212-no-policy".
	CodeDoctorBGPRFC8212NoPolicy = "doctor-bgp-rfc8212-no-policy"
	// CodeDoctorBGPCaptureDirectory is the doctor diagnostic code "doctor-bgp-capture-directory".
	CodeDoctorBGPCaptureDirectory = "doctor-bgp-capture-directory"
	// CodeDoctorBGPPrefixThreshold is the report-bus warning "a family's received
	// prefix count reached its warning threshold" (raisePrefixThreshold). The
	// login banner in bgp/config reads it.
	CodeDoctorBGPPrefixThreshold = "doctor-bgp-prefix-threshold"
	// CodeDoctorBGPPrefixStale is the report-bus warning "a peer's prefix limit
	// data is older than 180 days" (raisePrefixStale). The login banner in
	// bgp/config reads it.
	CodeDoctorBGPPrefixStale = "doctor-bgp-prefix-stale"

	// The report-bus codes a session raises (session_health.go,
	// session_prefix.go, peer.go, session_write.go). Each is registered as an
	// event code (register_diagnostic.go), so recent-events declares it and
	// answers its row with the fix the raise carried.
	codeDoctorBGPSessionStuck         = "doctor-bgp-session-stuck"
	codeDoctorBGPSessionFlap          = "doctor-bgp-session-flap"
	codeDoctorBGPEORTimeout           = "doctor-bgp-eor-timeout"
	codeDoctorBGPOpQueueFull          = "doctor-bgp-op-queue-full"
	codeDoctorBGPPrefixHold           = "doctor-bgp-prefix-hold"
	codeDoctorBGPNotificationSent     = "doctor-bgp-notification-sent"
	codeDoctorBGPNotificationReceived = "doctor-bgp-notification-received"
	codeDoctorBGPSessionDropped       = "doctor-bgp-session-dropped"
	codeDoctorBGPRouteCountAnomaly    = "doctor-bgp-route-count-anomaly"
	codeDoctorBGPSendHoldExpired      = "doctor-bgp-send-hold-expired"
	codeDoctorBGPRouterIDShared       = "doctor-bgp-router-id-shared"

	// The codes the bgp-runtime check declares (doctor_runtime.go).
	codeDoctorBGPPeersNotStarted      = configop.CodeDoctorBGPPeersNotStarted
	codeDoctorBGPFilterNotCompiled    = "doctor-bgp-filter-not-compiled"
	codeDoctorBGPConfigNotInEffect    = configop.CodeDoctorBGPConfigNotInEffect
	codeDoctorBGPFilterFailing        = policychain.CodeDoctorBGPFilterFailing
	codeDoctorBGPRecoveryOwnerMissing = "doctor-bgp-recovery-owner-missing"
	codeDoctorBGPListenerDown         = "doctor-bgp-listener-down"
	codeDoctorBGPAddressWatchStopped  = "doctor-bgp-address-watch-stopped"
	codeDoctorBGPNeighborWatchStopped = "doctor-bgp-neighbor-watch-stopped"
	codeDoctorBGPFamilyNotNegotiated  = "doctor-bgp-family-not-negotiated"
	codeDoctorBGPPathsLimitUnenforced = "doctor-bgp-paths-limit-unenforced"
	codeDoctorBGPReadPaused           = "doctor-bgp-read-paused"
	codeDoctorBGPTeardownNotQueued    = "doctor-bgp-session-teardown-not-queued"
	codeDoctorBGPContextExhausted     = "doctor-bgp-context-exhausted"
	codeDoctorBGPCaptureStopped       = "doctor-bgp-capture-stopped"
	codeDoctorBGPPeerAwaitsFilterData = "doctor-bgp-peer-awaits-filter-data"
	codeDoctorBGPPeerAwaitsAddress    = "doctor-bgp-peer-awaits-address"

	codeDoctorBGPAddressReadFailed   = "doctor-bgp-address-read-failed"
	codeDoctorBGPLinkLocalOmitted    = "doctor-bgp-link-local-omitted"
	codeDoctorBGPAcceptFailed        = "doctor-bgp-accept-failed"
	codeDoctorBGPReadinessUncredited = "doctor-bgp-readiness-uncredited"
	codeDoctorBGPRecoveryReset       = "doctor-bgp-recovery-reset"
	codeDoctorBGPPathsLimitIncident  = "doctor-bgp-paths-limit-incident"
	codeDoctorBGPBFDStartTimeout     = "doctor-bgp-bfd-start-timeout"
	codeDoctorBGPCacheAckTracking    = "doctor-bgp-cache-ack-tracking"
	codeDoctorBGPDepartedPathsKept   = "doctor-bgp-departed-paths-kept"
	codeDoctorBGPRetentionUnanswered = "doctor-bgp-retention-unanswered"

	exampleShowDoctor      = "ze show doctor"
	exampleShowErrors      = "ze show errors"
	exampleShowBGPPeerList = "ze show bgp peer"
	exampleShowWarnings    = "ze show warnings"
	// exampleShowBGPPeer is the command that shows one peer, its state and its
	// counters; peerShowFix narrows it to one peer with `| limit ip <address>`.
	exampleShowBGPPeer         = "ze show bgp peer"
	fixBFDUnavailable          = "ze show bfd"
	fixDefaultOriginateNotSent = exampleShowBGPPeerList
	fixRouteNotSent            = exampleShowBGPPeerList
	fixCachePressure           = "ze show cache"
	fixMalformedFromPeer       = exampleShowBGPPeerList
	// fixSharedRouterID is the configuration that says the sharing is intended.
	fixSharedRouterID = "set bgp session allow-shared-router-id true"
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{Code: codeDoctorBGPTombstoneIncomplete, Title: "Forwarded attribute-discard marker lacks local entries", Description: "Ze kept an upstream ATTR_TOMBSTONE while forwarding a route after a local attribute discard. The route carries the upstream discard history. Its marker omits this speaker's discard entries.", Examples: []string{exampleShowErrors}},
	{
		Code:  codeDoctorBGPRouterIDShared,
		Title: "Two BGP neighbors in one AS use the same router-id",
		Description: "Ze accepted a session whose router-id another neighbor in the same AS already used. " +
			"This is normal when both sessions reach one router, for example over IPv4 and IPv6. " +
			"Two different routers must not share a router-id: route reflection can then drop good routes as loops. " +
			"The warning clears when the session ends. " +
			"Remedy: when both are one router, run set bgp session allow-shared-router-id true, then commit. " +
			"When they are two routers, change the router-id of one of them. " +
			"To refuse such a session, set allow-shared-router-id to false.",
		Examples: []string{exampleShowWarnings, exampleShowBGPPeerList},
	},
	{Code: codeDoctorBGPAddressReadFailed, Title: "BGP interface address read failed", Description: "BGP could not read the interface address table for listener updates or for peer next hops. Each finding clears after that operation reads the table successfully.", Examples: []string{exampleShowDoctor}},
	{Code: codeDoctorBGPLinkLocalOmitted, Title: "Outgoing next hop lacked a link-local address", Description: "The running neighbor watch could not identify the link-local address of a third-party next hop. Check the named next hop in the shared link’s neighbor table.", Examples: []string{exampleShowDoctor}},
	{Code: codeDoctorBGPAcceptFailed, Title: "BGP listener accept failed", Description: "The socket could not accept a connection. The listener continues accepting connections. Check the named local socket and its kernel error.", Examples: []string{exampleShowDoctor}},
	{Code: codeDoctorBGPReadinessUncredited, Title: "BGP plugin readiness signal could not be applied", Description: "The named peer no longer existed or the sender had no process identity, so Ze could not credit the signal to a session. Inspect the plugin and current peers.", Examples: []string{exampleShowDoctor}},
	{Code: codeDoctorBGPRecoveryReset, Title: "BGP reset a session during route recovery", Description: "The recovery worker could not decide the replacement routes owed to this destination. Ze reset the session to resynchronize the advertised table.", Examples: []string{exampleShowDoctor}},
	{Code: codeDoctorBGPPathsLimitIncident, Title: "BGP path limit changed delivery of an UPDATE", Description: "The event identifies a path count or ranking failure, or a peer exceeding the advertised receive limit. Inspect the named peer and family before changing its limit.", Examples: []string{exampleShowDoctor}},
	{Code: codeDoctorBGPBFDStartTimeout, Title: "BFD did not come up in time to establish BGP", Description: "The BFD strict-mode start timer expired while BGP waited for BFD Up. Check the peer’s BFD session, authentication and reachability.", Examples: []string{exampleShowDoctor}},
	{Code: codeDoctorBGPCacheAckTracking, Title: "Cache consumer unregister cleanup is limited", Description: "An unordered consumer has no acknowledgement tracking slot. On unregister, entries it retained must wait for the cache safety valve. Inspect the registered cache consumers.", Examples: []string{exampleShowDoctor}},
	{Code: codeDoctorBGPDepartedPathsKept, Title: "Paths of the previous peer at an address were not purged", Description: "A peer of another AS connected from the address of a dynamic group member whose paths Graceful Restart can still retain. Ze purges those paths before it accepts the new peer. That purge failed, so Ze closed the new session, and the neighbor can connect again. Apply the fix the event names.", Examples: []string{exampleShowErrors}},
	{Code: codeDoctorBGPRetentionUnanswered, Title: "The RIB did not say whether it retains the paths of an idle peer", Description: "The idle time of a dynamic group member ended. Ze keeps a member while bgp-rib retains its paths (Graceful Restart), and bgp-rib gave no usable answer. The member stays and keeps its place under max-peers. Ze asks again after the next idle time. Apply the fix the event names.", Examples: []string{exampleShowErrors}},
	{Code: codeDoctorBGPFilterNotCompiled, Title: "BGP policy filter could not be compiled", Description: "An active filter attachment has no executable chain, or a dynamic peer resolved its attachment to an undefined filter. The finding names the peer, direction and filter.", Examples: []string{exampleShowDoctor}},
	{Code: codeDoctorBGPConfigNotInEffect, Title: "BGP configuration not in effect", Description: "A BGP reload, rollback, filter rebuild or import policy transaction failed. The finding identifies the affected operation.", Examples: []string{exampleShowDoctor}},
	{Code: codeDoctorBGPSendRefused, Title: "BGP UPDATE send permission denied", Description: "The compiled bus grants prevented a process from sending a route to this peer. The finding names the process and the affected grant.", Examples: []string{exampleShowDoctor}},
	{Code: codeDoctorBGPForwardSuppressed, Title: "Forwarded route suppressed", Description: "BGP could not forward routes to this destination. The live finding gives the reason and counts for the peer.", Examples: []string{exampleShowDoctor}},
	{Code: codeDoctorBGPASSetWithdrawn, Title: "AS_SET routes withdrawn", Description: "RFC 9774 made this speaker withdraw routes containing AS_SET or AS_CONFED_SET in place of advertising them. The finding names the peer and route count.", Examples: []string{exampleShowDoctor}},
	{Code: codeDoctorBGPReceivedRouteRefused, Title: "Received BGP routes refused", Description: "The peer sent well-formed routes that Ze does not use. The live finding gives the reason and counts for the peer. There are two causes. The first is a multicast prefix (inside 224.0.0.0/4 or ff00::/8) announced as an IPv4 or IPv6 unicast route: Ze ignores the prefix and keeps the other routes of the UPDATE. Stop the peer from announcing it. The second is the next hop. A route whose only next hop is link-local is refused when the route to the peer goes through another router, because the address then names a host on a link Ze does not share with it. When that route has a link-local gateway, Ze keeps a next hop that is that gateway or a resolved neighbor on its link, and refuses any other. Make the peer send a global IPv6 next hop, set one in an import filter, or peer over the shared link.", Examples: []string{exampleShowDoctor, exampleShowBGPPeer}},
	{Code: codeDoctorBGPASPathEditSkipped, Title: "AS path edit skipped", Description: "BGP could not safely apply the AS path edit on routes for the named peer.", Examples: []string{exampleShowDoctor}},
	{
		Code:        codeDoctorBGPPeerCongested,
		Title:       "BGP destination cannot keep up with forwarded routes",
		Description: "The forwarding worker has a backlog, a destination write failed, or congestion forced a connection shutdown. Inspect the destination connection and the overflow depth. A drained worker clears the backlog finding. A new Established connection clears the previous connection's failure.",
		Examples:    []string{exampleShowDoctor, exampleShowBGPPeerList},
	},
	{Code: codeDoctorBGPRecoveryOwnerMissing, Title: "BGP could not elect a replacement route",
		Description: "A withdrawal needed RIB recovery, but no plugin owns its command or the owner's bus grants exclude this source. Configure the RIB endpoint or restore the named UPDATE grant and commit.", Examples: []string{exampleShowDoctor}},
	{Code: codeDoctorBGPListenerDown, Title: "BGP listener is unavailable",
		Description: "Connections to the named local address and port cannot be accepted. Restore the local address, free the port or correct its service privileges as the bind error directs. A listener whose address is not in place yet waits for it, and the message then says so: the finding clears when the listener opens.", Examples: []string{exampleShowDoctor}},
	{Code: codeDoctorBGPAddressWatchStopped, Title: "BGP lost its interface address watch",
		Description: "Local address changes no longer start or stop BGP listeners or refresh connected next hops. The finding gives the kernel backend remedy and clears when the subscription recovers.", Examples: []string{exampleShowDoctor}},
	{Code: codeDoctorBGPNeighborWatchStopped, Title: "BGP neighbor table updates are unavailable",
		Description: "A subscription failure prevents further neighbor change notifications. A failed refresh prevents BGP from reading current link-local next hops. The row gives the cause and corresponding backend remedy.", Examples: []string{exampleShowDoctor}},
	{Code: codeDoctorBGPFamilyNotNegotiated, Title: "Configured BGP family was not negotiated",
		Description: "An established session cannot exchange routes of this configured family. Enable it on the remote speaker or disable it locally and commit.", Examples: []string{exampleShowDoctor}},
	{Code: codeDoctorBGPPathsLimitUnenforced, Title: "A negotiated PATHS-LIMIT cannot be enforced",
		Description: "The named family has no NLRI splitter, so Ze cannot count the paths it sends or receives. Load its decoder or disable the family and commit.", Examples: []string{exampleShowDoctor}},
	{Code: codeDoctorBGPReadPaused, Title: "BGP reads are waiting for a shared buffer",
		Description: "The named session waits for the shared read pool to release a buffer. Inspect slow consumers or increase the configured pool budget. Reads resume as buffers return.", Examples: []string{exampleShowDoctor}},
	{Code: codeDoctorBGPContextExhausted, Title: "BGP encoding context registry is exhausted",
		Description: "An unset receive or send context ID prevents ASN width and ADD-PATH conversion for affected UPDATEs. Restart the daemon using the command shown to recreate its process-wide registry.", Examples: []string{exampleShowDoctor}},
	{Code: codeDoctorBGPCaptureStopped, Title: "A running BGP capture stopped recording",
		Description: "The configured file exceeded its size limit or a write or rotation failed. Check the named file, free disk space or adjust the maximum size and rotation policy, then start a fresh capture.", Examples: []string{exampleShowDoctor}},

	{
		Code:  codeDoctorBGPPeerAwaitsFilterData,
		Title: "A BGP peer waits for the data of an import filter",
		Description: "An import filter of the peer needs data it does not hold yet, such as a prefix list, or its plugin does not answer. " +
			"Ze brings up no session with the peer meanwhile, because the filter would judge its routes wrongly. " +
			"The warning appears when the peer has waited more than one minute. The peer starts by itself once the data is there, and the warning clears when it starts, stops or is removed. " +
			"Remedy: run the command the finding gives, which fetches the data or restarts the plugin. ze show bgp peer gives the same reason in reason-detail.",
		Examples: []string{exampleShowDoctor, exampleShowBGPPeerList, "ze show diagnostic " + codeDoctorBGPPeerAwaitsFilterData},
	},
	{
		Code:  codeDoctorBGPPeerAwaitsAddress,
		Title: "A BGP peer waits for its local address",
		Description: "No interface of this router has the address that the configuration gives as the local address of the peer, so Ze starts no session with it. " +
			"The warning appears when the peer has waited more than one minute. The peer starts by itself once an interface has the address, and the warning clears when it starts, stops, is disabled or is removed. " +
			"Remedy: put the address on an interface, or change it with the set command the finding gives, then commit. ze show interface | summary lists the addresses of this router. ze show bgp peer gives the same reason in reason-detail.",
		Examples: []string{exampleShowDoctor, exampleShowBGPPeerList, "ze show diagnostic " + codeDoctorBGPPeerAwaitsAddress},
	},
	{
		Code:        CodeDoctorBGPGRMarker,
		Title:       "BGP graceful restart marker unavailable",
		Description: "BGP could not reserve, prepare or consume its local graceful restart marker. Failed preparation rejects the requested restart, reboot or restore and leaves Ze serving. When startup cannot read the marker, BGP starts without restart flags. When it read the marker and could not save that it was used, BGP sets the Restart State bit alone. Correct the reported filesystem access or capacity failure. Restarting the named capability provider retries the reservation. Then repeat the original request.",
		Examples:    []string{exampleShowErrors, exampleShowDoctor},
	},
	{
		Code:  codeDoctorBGPPeerNotReading,
		Title: "BGP session closed: the peer accepted no data for the write budget",
		Description: "ze had data to send to a BGP peer, and the peer accepted none of it for the whole write budget: its TCP connection stayed open and its receive window stayed shut. " +
			"A peer in that state is not processing BGP messages, and a write that waits for it holds the session, so ze closed the connection without a NOTIFICATION, which the peer could not have read. " +
			"ze connects to the peer again by itself, and sends its routes again once the session is Established. " +
			"The event names the peer and the budget that passed. The budget of a route write is ze.fwd.write.deadline (30s by default); a KEEPALIVE, OPEN or NOTIFICATION has a third of the hold time, between 10s and 30s. " +
			"Remedy: on the peer, find why its BGP process stopped reading (CPU load, a stalled process, a full input queue). " +
			"Raise ze.fwd.write.deadline only when the peer is known to be slow and healthy.",
		Examples: []string{exampleShowDoctor, exampleShowErrors, exampleShowBGPPeerList, "ze show diagnostic doctor-bgp-peer-not-reading"},
	},
	{
		Code:  codeDoctorBGPWritePathHeld,
		Title: "BGP session closed while another writer held its write path",
		Description: "ze had to close a BGP session, and a writer of that session still held the session's write path when the wait for it ran out. " +
			"The wait is one second when a hold timer or a send hold timer expired, and the control budget (a third of the hold time, between 10s and 30s) for every other close. " +
			"ze does not wait longer for a writer that the close itself would unblock: it fails that writer's socket write, closes the connection, and drops what the writer had not sent. " +
			"When a NOTIFICATION was due and the write path was held for its whole wait, the peer is not told why the session ended. " +
			"The usual cause is a peer that stopped reading with its connection open, so a route write to it was blocked. " +
			"The other cause is a plugin that does not take the events ze delivers to it, which keeps a writer waiting: the peer then connects again only when that plugin drains or stops. " +
			"Remedy: on the peer, find why its BGP process stopped reading (CPU load, a stalled process). When the peer reads normally, run `ze show doctor`: its plugin rows name a plugin that stopped, crashed, or whose event batches failed or were slow to complete. A plugin that still holds one batch has no such row until that batch ends.",
		Examples:     []string{exampleShowDoctor, exampleShowErrors, exampleShowBGPPeerList, "ze show diagnostic doctor-bgp-write-path-held"},
		RelatedCodes: []string{codeDoctorBGPPeerNotReading},
	},
	{
		Code:  codeDoctorBGPASZeroOutbound,
		Title: "BGP route withdrawn because an AS attribute contains zero",
		Description: "A route source or export policy supplied AS zero in AS_PATH, AS4_PATH, AGGREGATOR or AS4_AGGREGATOR. " +
			"RFC 7607 forbids advertising that route, so ze withheld the announcement and withdrew any older advertised version through the normal ownership checks. " +
			"The BGP session stays open. The event names the peer and attribute; repeated events are rate limited per session. " +
			"Remedy: remove AS zero from the route source, plugin or export policy and send the corrected route again. " +
			"Use ze show errors to find the affected peer and attribute.",
		Examples: []string{exampleShowDoctor, exampleShowErrors, "ze show diagnostic doctor-bgp-as-zero-outbound"},
	},
	{
		Code:        CodeDoctorBGPRFC8212NoPolicy,
		Title:       "An external BGP direction has no explicit policy",
		Description: "RFC8212 Section3 prevents an external peer's unconfigured import direction from contributing learned routes or its unconfigured export direction from sending routes. Configure an explicit policy with the peer or group's editor command and commit it. An explicit rejecting final also resolves the absence. The doctor result describes its supplied saved configuration.",
		Examples:    []string{doctorJSONExample, exampleShowBGPPeerList},
	},
	{
		Code:         CodeDoctorBGPCaptureDirectory,
		Title:        "BGP capture directory not usable",
		Description:  "A BGP peer sets capture{enabled true} but the configured capture directory cannot be created or written by the ze user. The session will still establish: protocol event capture is a diagnostic aid and never blocks BGP. It will simply record nothing, which is indistinguishable from a quiet peer unless doctor says so. Remedy: create the directory and give the ze user write access, name a writable path in the peer's capture{directory ...}, or set capture{enabled false}.",
		Examples:     []string{doctorJSONExample, "ze show diagnostic doctor-bgp-capture-directory"},
		RelatedCodes: []string{"doctor-write-destination"},
	},
	{
		Code:  codeDoctorBGPBFDUnavailable,
		Title: "BGP BFD session release or operation failed",
		Description: "The BGP reactor could not open or release a peer's BFD session with the BFD engine, or the engine stopped. Strict peers require BFD, while a non-strict peer can continue without it. " +
			"The BGP peer continued tearing down or canceling its start, so a stale BFD hold may remain active until BFD clears it. " +
			"Remedy: inspect active BFD sessions with ze show bfd and check ze show errors for the peer and cause.",
		Examples: []string{exampleShowDoctor, exampleShowErrors, fixBFDUnavailable, "ze show diagnostic " + codeDoctorBGPBFDUnavailable},
	},
	{
		Code:  CodeDoctorBGPDefaultOriginateNotSent,
		Title: "BGP default-originate route was not sent to peer",
		Description: "A peer has default-originate configured for an address family, but Ze could not send the originated default route on the established session. " +
			"The peer will not receive the default route until the session recovers or the next-hop and policy configuration is corrected. " +
			"Remedy: check peer state and capabilities with ze show bgp and inspect ze show errors for the peer and family.",
		Examples: []string{exampleShowDoctor, exampleShowErrors, fixDefaultOriginateNotSent, "ze show diagnostic " + CodeDoctorBGPDefaultOriginateNotSent},
	},
	{
		Code:  codeDoctorBGPRouteNotSent,
		Title: "BGP route was not sent to peer",
		Description: "Ze could not resolve a next hop or encode a configured static, queued, or plugin route for an established BGP peer, so that route was skipped while the session stayed up. " +
			"The peer will lack the skipped prefix until the route's next hop, negotiated capabilities, or message size limits are corrected. " +
			"Remedy: inspect peer state and capabilities with ze show bgp and check ze show errors for the peer and prefix.",
		Examples: []string{exampleShowDoctor, exampleShowErrors, fixRouteNotSent, "ze show diagnostic " + codeDoctorBGPRouteNotSent},
	},
	{
		Code:  codeDoctorBGPCachePressure,
		Title: "BGP recent-UPDATE cache pressure or missing acknowledgement",
		Description: "A plugin batch acknowledgement against the BGP recent-UPDATE cache failed because one or more cached UPDATE entries had already expired or been evicted. " +
			"This indicates cache pressure or a delayed consumer behind the cache window. " +
			"The runtime check names the actual consumers still owing acknowledgements, the current entry count, the soft limit and recent forced evictions. Remedy: inspect retained entries with ze show cache and check ze show errors for the plugin name and update ID.",
		Examples: []string{exampleShowDoctor, exampleShowErrors, fixCachePressure, "ze show diagnostic " + codeDoctorBGPCachePressure},
	},
	{
		Code:  codeDoctorBGPMalformedFromPeer,
		Title: "BGP UPDATE attribute section from peer could not be indexed",
		Description: "A received BGP UPDATE reached publication with an attribute section whose span index could not be built. " +
			"Downstream consumers receive the parse error rather than indexed attributes for that UPDATE. " +
			"Remedy: inspect the peer session with ze show bgp and check ze show errors for the peer and parse failure.",
		Examples: []string{exampleShowDoctor, exampleShowErrors, fixMalformedFromPeer, "ze show diagnostic " + codeDoctorBGPMalformedFromPeer},
	},
	{
		Code:  codeDoctorBGPSessionStuck,
		Title: "BGP peer has not reached Established for five minutes",
		Description: "A configured BGP peer stayed outside Established for five minutes: ze keeps trying, and the peer either does not answer or refuses the session. " +
			"No route is exchanged with it until it establishes. A peer held down after a prefix limit, or stopped by an operator, is not reported. " +
			"The warning clears when the peer reaches Established, stops or is held down. " +
			"Remedy: read the peer's state and last error with ze show bgp peer | limit ip <address>, then check reachability, the AS numbers and the peer's own configuration.",
		Examples: []string{exampleShowDoctor, exampleShowWarnings, exampleShowBGPPeer, "ze show diagnostic " + codeDoctorBGPSessionStuck},
	},
	{
		Code:  codeDoctorBGPSessionFlap,
		Title: "BGP session is flapping",
		Description: "The BGP session with a peer left Established three times within five minutes. " +
			"Each drop withdraws the peer's routes and sends them again, so the routes it carries are unstable. " +
			"The warning clears once the last three drops are older than five minutes, or when the peer stops. " +
			"Remedy: read the peer's drops and NOTIFICATIONs with ze show bgp peer | limit ip <address> and ze show errors, then fix the link, the hold time or the peer.",
		Examples: []string{exampleShowDoctor, exampleShowWarnings, exampleShowBGPPeer, "ze show diagnostic " + codeDoctorBGPSessionFlap},
	},
	{
		Code:  codeDoctorBGPEORTimeout,
		Title: "BGP peer did not send End-of-RIB within its Graceful Restart time",
		Description: "After a session with Graceful Restart reached Established, the peer did not send End-of-RIB for every negotiated family within the restart time. " +
			"Ze cannot tell when the peer finished sending its routes for those families, so their stale routes are kept longer than they should be. " +
			"The warning clears when the last End-of-RIB arrives or the session ends. " +
			"Remedy: read the pending families with ze show bgp peer | limit ip <address>, and check the peer's Graceful Restart configuration.",
		Examples: []string{exampleShowDoctor, exampleShowWarnings, exampleShowBGPPeer, "ze show diagnostic " + codeDoctorBGPEORTimeout},
	},
	{
		Code:  codeDoctorBGPOpQueueFull,
		Title: "BGP peer operation queue is full",
		Description: "A peer's queue of operations waiting for its session reached its cap, so Ze dropped the named announcement, withdrawal, teardown or route-refresh marker. " +
			"A dropped withdrawal leaves the peer forwarding to a prefix this router took back. " +
			"Remedy: inspect the peer with ze show bgp peer | limit ip <address> and retry the operation after the queue drains.",
		Examples: []string{exampleShowDoctor, exampleShowWarnings, "ze show diagnostic " + codeDoctorBGPOpQueueFull},
	},
	{
		Code:  codeDoctorBGPTeardownNotQueued,
		Title: "BGP session still needs to close",
		Description: "The peer's operation queue was full when Ze tried to close the current session. " +
			"The session is still running despite an administrative hold, or newly attached processes may lack routes the session received before they attached. " +
			"Retry the shutdown or restart after the queue drains. The finding gives the command to run.",
		Examples: []string{exampleShowDoctor, "ze show diagnostic " + codeDoctorBGPTeardownNotQueued},
	},
	{
		Code:  CodeDoctorBGPPrefixThreshold,
		Title: "BGP peer prefix count reached its warning threshold",
		Description: "The number of prefixes a peer sent for one family reached the warning threshold of its prefix limit. " +
			"When the count passes the maximum, ze ends the session or drops the excess, as the family's teardown setting says. " +
			"The warning clears when the count falls below the threshold. Recent events record the count and maximum when Ze refuses an UPDATE above the maximum. " +
			"Remedy: when the peer's table is expected to be this large, raise the limit with set bgp peer <name> session family <family> prefix maximum <n>, then commit.",
		Examples: []string{exampleShowDoctor, exampleShowWarnings, "ze show diagnostic " + CodeDoctorBGPPrefixThreshold},
	},
	{
		Code:  codeDoctorBGPPrefixHold,
		Title: "BGP peer held down after its prefix limit",
		Description: "A family of the peer passed its prefix maximum, ze ended the session, and the family asks for no reconnect, so the peer is held down. " +
			"It stays down until an operator recreates it, by a change to the peer's configuration that is committed. " +
			"Remedy: fix the peer's table, or raise its limit with set bgp peer <name> session family <family> prefix maximum <n>, then commit.",
		Examples: []string{exampleShowDoctor, exampleShowWarnings, "ze show diagnostic " + codeDoctorBGPPrefixHold},
	},
	{
		Code:  CodeDoctorBGPPrefixStale,
		Title: "BGP peer prefix limit data is more than 180 days old",
		Description: "A peer's prefix limits carry an updated date more than 180 days old, so the maximum may no longer fit the peer's table. " +
			"The limits are still enforced. The warning clears when the peer is added or reloaded with a fresher date, or removed. " +
			"Remedy: fetch fresh limits and their date from PeeringDB with update bgp peer <address> prefix, then commit.",
		Examples: []string{exampleShowDoctor, exampleShowWarnings, "ze show diagnostic " + CodeDoctorBGPPrefixStale},
	},
	{
		Code:  codeDoctorBGPNotificationSent,
		Title: "BGP NOTIFICATION sent to a peer",
		Description: "Ze sent a BGP NOTIFICATION to a peer, which ends the session. The event carries the error code and subcode, which say why: an operator teardown, a hold timer expiry, a prefix limit or a protocol error. " +
			"Remedy: read the peer's state with ze show bgp peer | limit ip <address> and the code and subcode with ze show errors.",
		Examples: []string{exampleShowDoctor, exampleShowErrors, exampleShowBGPPeer, "ze show diagnostic " + codeDoctorBGPNotificationSent},
	},
	{
		Code:  codeDoctorBGPNotificationReceived,
		Title: "BGP NOTIFICATION received from a peer",
		Description: "A peer sent ze a BGP NOTIFICATION, which ends the session. The event carries the error code and subcode the peer gave. " +
			"Remedy: read the peer's state with ze show bgp peer | limit ip <address>, and look for the cause in the peer's own log.",
		Examples: []string{exampleShowDoctor, exampleShowErrors, exampleShowBGPPeer, "ze show diagnostic " + codeDoctorBGPNotificationReceived},
	},
	{
		Code:  codeDoctorBGPSessionDropped,
		Title: "BGP session ended without a NOTIFICATION",
		Description: "An Established BGP session ended with no NOTIFICATION exchanged: the TCP connection was lost, the peer closed it, or ze closed it and no NOTIFICATION reached the peer. " +
			"The event carries the reason. " +
			"Remedy: read the peer's state with ze show bgp peer | limit ip <address>, then check the link and the peer.",
		Examples: []string{exampleShowDoctor, exampleShowErrors, exampleShowBGPPeer, "ze show diagnostic " + codeDoctorBGPSessionDropped},
	},
	{
		Code:  codeDoctorBGPRouteCountAnomaly,
		Title: "BGP peer withdrew more than half its prefixes in one UPDATE",
		Description: "The number of prefixes a peer holds fell by more than half in a single UPDATE. Tables under 100 prefixes are not judged. " +
			"The drop already happened even when the count recovers, so it is an event. " +
			"Remedy: read the peer with ze show bgp peer | limit ip <address>, and check the peer and its upstreams for a lost route source.",
		Examples: []string{exampleShowDoctor, exampleShowErrors, exampleShowBGPPeer, "ze show diagnostic " + codeDoctorBGPRouteCountAnomaly},
	},
	{
		Code:  codeDoctorBGPSendHoldExpired,
		Title: "BGP Send Hold Timer expired: ze could not send to the peer",
		Description: "Ze could not send any data to a peer for the whole Send Hold Time (RFC 9687): the peer's TCP receive window stayed shut. " +
			"Ze ended the session and connects again by itself. " +
			"Remedy: read the peer with ze show bgp peer | limit ip <address>, and find why its BGP process stopped reading (CPU load, a stalled process).",
		Examples: []string{exampleShowDoctor, exampleShowErrors, exampleShowBGPPeer, "ze show diagnostic " + codeDoctorBGPSendHoldExpired},
	},
	{
		Code:  codeDoctorBGPPeersNotStarted,
		Title: "BGP peers were not started",
		Description: "The BGP engine refused to start its peers, for example because a configured family has no plugin that decodes it. " +
			"Load the plugin that decodes the family, or delete the family and commit. " +
			"An accepted correction starts the affected peers. When all families have decoders, the remaining waiting peers start.",
		Examples: []string{exampleShowDoctor, "ze show diagnostic " + codeDoctorBGPPeersNotStarted},
	},
	{
		Code:  codeDoctorBGPFilterFailing,
		Title: "BGP filter modification could not be applied",
		Description: "A filter asked to change a route's attributes and the change could not be applied: no handler serves that attribute, or the handler refused the change. " +
			"Ze does not send the route unchanged, because it would carry the attribute the filter meant to change, so the route is not sent to that peer. " +
			"Remedy: check the filter with show policy test, and load the plugin that handles the attribute.",
		Examples: []string{exampleShowDoctor, "ze show diagnostic " + codeDoctorBGPFilterFailing},
	},
	{
		Code:  codeDoctorBGPDrainIncomplete,
		Title: "BGP graceful-shutdown drain did not tag or replay all routes",
		Description: "During a BGP graceful-shutdown stop drain (RFC 8326), Adj-RIB-Out replay did not complete (bgp-rib absent, event barrier failed, or drain-replay failed), a destination peer suppressed standard communities, a path had unknown provenance, or a near-maximum UPDATE left no room for GRACEFUL_SHUTDOWN / LOCAL_PREF 0 and went out unchanged. " +
			"Remedy: inspect the drain log entries with ze show log recent | limit component bgp and verify bgp-rib and peer send-community settings.",
		Examples: []string{exampleShowDoctor, exampleShowErrors, "ze show diagnostic " + codeDoctorBGPDrainIncomplete},
	},
}

// registerDoctorCodes registers this package's doctor diagnostic codes.
func registerDoctorCodes() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: reactor: doctor code registration refused: " + err.Error())
		}
	}
}

// doctorJSONExample is the example command that prints every doctor finding
// as JSON.
const doctorJSONExample = "ze doctor '|' json"

// The two lists of plugins a fix names. showSubsystemListCommand says which
// plugins ze started and whether each runs. showPluginListCommand says which
// plugins this binary holds, and the commands each serves.
const (
	showSubsystemListCommand = "ze show system subsystem list"
	showPluginListCommand    = "ze show plugin list"
)
