// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// Wire types of the Tailscale control protocol (tailcfg in tailscale.com),
// as JSON: only the fields the control client reads or sends are typed, the
// rest pass through. Also the text forms of keys ("nodekey:<hex>", ...).

// ---- Keys ----

/** Prefixes of Tailscale's key text forms. */
export type KeyPrefix = "privkey" | "mkey" | "nodekey" | "discokey" | "chalpub";

/** Encodes a raw 32-byte key as "<prefix>:<hex>". */
export function keyToText(prefix: KeyPrefix, raw: Uint8Array): string {
	if (raw.length !== 32) throw new Error(`key: ${prefix} key must be 32 bytes`);
	let s = prefix + ":";
	for (let i = 0; i < 32; i++) s += raw[i]!.toString(16).padStart(2, "0");
	return s;
}

/** Decodes "<prefix>:<hex>" (prefix checked when given) into 32 raw bytes. */
export function keyFromText(text: string, prefix?: KeyPrefix): Uint8Array {
	const colon = text.indexOf(":");
	const got = colon < 0 ? "" : text.slice(0, colon);
	if (colon < 0 || (prefix && got !== prefix)) throw new Error(`key: expected ${prefix ?? "<prefix>"}:<hex>, got ${JSON.stringify(text.slice(0, 16))}`);
	const hex = text.slice(colon + 1);
	if (!/^[0-9a-fA-F]{64}$/.test(hex)) throw new Error(`key: bad hex in ${got} key`);
	const out = new Uint8Array(32);
	for (let i = 0; i < 32; i++) out[i] = parseInt(hex.slice(2 * i, 2 * i + 2), 16);
	return out;
}

/** The all-zero node key Go sends for an unset key.NodePublic. */
export const ZERO_NODE_KEY = "nodekey:" + "0".repeat(64);

// ---- tailcfg ----

/** tailcfg.NetInfo (what the client knows about its network). */
export interface NetInfo {
	/** Home DERP region ID the client chose. */
	PreferredDERP?: number;
	/** Latency in seconds per "<region>-v4" / "<region>-v6". */
	DERPLatency?: Record<string, number>;
	/** opt.Bool fields are JSON booleans (or null), not strings. */
	WorkingUDP?: boolean | null;
	WorkingIPv6?: boolean | null;
	OSHasIPv6?: boolean | null;
	MappingVariesByDestIP?: boolean | null;
	HavePortMap?: boolean;
	LinkType?: string;
	[key: string]: unknown;
}

/** tailcfg.Hostinfo. */
export interface Hostinfo {
	IPNVersion?: string;
	BackendLogID?: string;
	FrontendLogID?: string;
	OS?: string;
	OSVersion?: string;
	Hostname?: string;
	GoArch?: string;
	App?: string;
	DeviceModel?: string;
	RequestTags?: string[];
	RoutableIPs?: string[];
	NetInfo?: NetInfo;
	/** opt.Bool: a JSON boolean. */
	Userspace?: boolean | null;
	UserspaceRouter?: boolean | null;
	[key: string]: unknown;
}

/** tailcfg.RegisterRequest. */
export interface RegisterRequest {
	Version: number;
	NodeKey: string;
	OldNodeKey: string;
	NLKey?: string;
	Auth?: { AuthKey?: string };
	/** RFC 3339; a time in the past logs out. */
	Expiry?: string;
	/** The AuthURL of an earlier response; the server answers once it is visited. */
	Followup?: string;
	Hostinfo: Hostinfo;
	Ephemeral?: boolean;
	Timestamp?: string;
	Tailnet?: string;
}

/** tailcfg.User / Login, as the register response carries them. */
export interface UserInfo {
	ID?: number;
	DisplayName?: string;
	LoginName?: string;
	ProfilePicURL?: string;
	[key: string]: unknown;
}

/** tailcfg.RegisterResponse. */
export interface RegisterResponse {
	User?: UserInfo;
	Login?: UserInfo;
	NodeKeyExpired?: boolean;
	MachineAuthorized?: boolean;
	/** Set while authorization is pending: the user must visit it. */
	AuthURL?: string;
	Error?: string;
	[key: string]: unknown;
}

/** tailcfg.MapRequest. */
export interface MapRequest {
	Version: number;
	/** "zstd" or "" (no compression); this client only handles "". */
	Compress?: string;
	KeepAlive?: boolean;
	NodeKey: string;
	DiscoKey: string;
	Stream?: boolean;
	Hostinfo: Hostinfo;
	MapSessionHandle?: string;
	MapSessionSeq?: number;
	/** "ip:port" strings. */
	Endpoints?: string[];
	EndpointTypes?: number[];
	TKAHead?: string;
	ReadOnly?: boolean;
	OmitPeers?: boolean;
	DebugFlags?: string[];
}

/** tailcfg.DERPNode. */
export interface DERPNode {
	Name: string;
	RegionID: number;
	HostName: string;
	CertName?: string;
	IPv4?: string;
	IPv6?: string;
	STUNPort?: number;
	STUNOnly?: boolean;
	DERPPort?: number;
	InsecureForTests?: boolean;
	STUNTestIP?: string;
	CanPort80?: boolean;
	[key: string]: unknown;
}

/** tailcfg.DERPRegion. */
export interface DERPRegion {
	RegionID: number;
	RegionCode: string;
	RegionName: string;
	Latitude?: number;
	Longitude?: number;
	Avoid?: boolean;
	NoMeasureNoHome?: boolean;
	Nodes: DERPNode[];
	[key: string]: unknown;
}

/** tailcfg.DERPMap. Regions is keyed by the region ID in decimal. */
export interface DERPMap {
	HomeParams?: { RegionScore?: Record<string, number> };
	Regions: Record<string, DERPRegion>;
	omitDefaultRegions?: boolean;
	[key: string]: unknown;
}

/** tailcfg.Node, as normalised by the client (see TailNode). */
export interface WireNode {
	ID: number;
	StableID?: string;
	/** MagicDNS FQDN with a trailing dot. */
	Name?: string;
	User?: number;
	Sharer?: number;
	Key: string;
	/** RFC 3339; absent or "0001-01-01T00:00:00Z" when the key does not expire. */
	KeyExpiry?: string;
	KeySignature?: string;
	Machine?: string;
	DiscoKey?: string;
	/** CIDR prefixes, e.g. "100.64.0.1/32". */
	Addresses?: string[];
	AllowedIPs?: string[] | null;
	/** "ip:port" strings. */
	Endpoints?: string[];
	/** Legacy home DERP as "127.3.3.40:<region>". */
	DERP?: string;
	HomeDERP?: number;
	Hostinfo?: Hostinfo;
	Created?: string;
	Cap?: number;
	Tags?: string[];
	PrimaryRoutes?: string[];
	LastSeen?: string | null;
	Online?: boolean | null;
	MachineAuthorized?: boolean;
	Capabilities?: string[];
	CapMap?: Record<string, unknown[] | null>;
	UnsignedPeerAPIOnly?: boolean;
	ComputedName?: string;
	ComputedNameWithHost?: string;
	Expired?: boolean;
	IsWireGuardOnly?: boolean;
	IsJailed?: boolean;
	[key: string]: unknown;
}

/**
 * A node of the netmap (self or peer): tailcfg.Node with the legacy DERP
 * field folded into HomeDERP and AllowedIPs filled in from Addresses when
 * the server left it out.
 */
export interface TailNode extends WireNode {
	AllowedIPs: string[];
	Addresses: string[];
	Endpoints: string[];
	/** Home DERP region ID, 0 when unknown. */
	HomeDERP: number;
}

/** tailcfg.PeerChange (MapResponse.PeersChangedPatch). */
export interface PeerChange {
	NodeID: number;
	DERPRegion?: number;
	Cap?: number;
	CapMap?: Record<string, unknown[] | null>;
	Endpoints?: string[];
	Key?: string;
	KeySignature?: string;
	DiscoKey?: string;
	Online?: boolean;
	LastSeen?: string;
	KeyExpiry?: string;
}

/** tailcfg.FilterRule. */
export interface FilterRule {
	SrcIPs: string[];
	SrcBits?: number[];
	DstPorts?: { IP: string; Bits?: number | null; Ports: { First: number; Last: number } }[];
	IPProto?: number[];
	CapGrant?: unknown[];
	[key: string]: unknown;
}

/** dnstype.Resolver. */
export interface DNSResolver {
	Addr?: string;
	BootstrapResolution?: string[];
	UseWithExitNode?: boolean;
	[key: string]: unknown;
}

/** tailcfg.DNSConfig. */
export interface DNSConfig {
	Resolvers?: DNSResolver[];
	Routes?: Record<string, DNSResolver[] | null>;
	FallbackResolvers?: DNSResolver[];
	Domains?: string[];
	Proxied?: boolean;
	Nameservers?: string[];
	CertDomains?: string[];
	ExtraRecords?: { Name: string; Type?: string; Value: string }[];
	[key: string]: unknown;
}

/** tailcfg.UserProfile. */
export interface UserProfile {
	ID: number;
	LoginName?: string;
	DisplayName?: string;
	ProfilePicURL?: string;
	[key: string]: unknown;
}

/** tailcfg.PingRequest. */
export interface PingRequest {
	URL: string;
	URLIsNoise?: boolean;
	Log?: boolean;
	Types?: string;
	IP?: string;
	Payload?: unknown;
}

/** tailcfg.MapResponse. */
export interface MapResponse {
	MapSessionHandle?: string;
	Seq?: number;
	KeepAlive?: boolean;
	PingRequest?: PingRequest;
	PopBrowserURL?: string;
	Node?: WireNode;
	DERPMap?: DERPMap;
	Peers?: WireNode[];
	PeersChanged?: WireNode[];
	PeersRemoved?: number[];
	PeersChangedPatch?: PeerChange[];
	PeerSeenChange?: Record<string, boolean>;
	OnlineChange?: Record<string, boolean>;
	DNSConfig?: DNSConfig;
	Domain?: string;
	PacketFilter?: FilterRule[] | null;
	PacketFilters?: Record<string, FilterRule[] | null>;
	UserProfiles?: UserProfile[];
	Health?: string[] | null;
	SSHPolicy?: unknown;
	ControlTime?: string;
	Debug?: unknown;
	[key: string]: unknown;
}

/** GET /key response (tailcfg.OverTLSPublicKeyResponse). */
export interface ServerKeys {
	legacyPublicKey?: string;
	/** The Noise key, "mkey:<hex>". */
	publicKey: string;
}
