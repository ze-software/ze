// Design: docs/architecture/testing/interop.md -- BNG Blaster as a lab peer
// Related: cycle.go -- the session checks this peer drives
// Related: control.go -- the control-socket client
// Related: register_images.go -- the pinned image
//
// Package bngblaster runs RtBrick's BNG Blaster as one peer of the PPPoE and
// L2TP labs. It simulates many subscriber lines, so a lab can check that Ze
// brings every line up, takes every line down, and keeps nothing afterwards.
// BNG Blaster is a separate program with its own protocol code: a fault in
// Ze's PPP, PPPoE or L2TP packages cannot hide on both sides.
package bngblaster

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"strconv"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	// PeerName is the name both labs give the BNG Blaster container.
	PeerName = "bngblaster"

	// Username and Password are the one subscriber account of the scenarios.
	// Every line logs in with it: the login itself is not what they measure.
	Username = "line"
	Password = "ze-line-fixture-secret" //nolint:gosec // synthetic lab-fixture subscriber password
	// TunnelSecret is the L2TP tunnel secret of the L2TP scenario.
	TunnelSecret = "ze-tunnel-fixture-secret" //nolint:gosec // synthetic lab-fixture L2TP tunnel secret

	labInterface = "eth0"

	linesVariable  = "ZE_LAB_LINES"
	cyclesVariable = "ZE_LAB_CYCLES"
	rateVariable   = "ZE_LAB_LINE_RATE"

	defaultLines  = 100
	defaultCycles = 3
	defaultRate   = 400

	// maxLines is the smallest limit of the two scenarios: their address pool
	// is one /16, and one L2TP tunnel holds at most 65535 sessions.
	maxLines  = 65000
	maxCycles = 1000
	maxRate   = 65535
)

// Access is how the simulated lines reach Ze.
type Access uint8

const (
	// AccessUnspecified is the zero value, which no scenario may use.
	AccessUnspecified Access = iota
	// AccessPPPoE sends PPPoE discovery and PPP on the lab network itself.
	AccessPPPoE
	// AccessL2TP carries every line in one L2TPv2 tunnel, BNG Blaster as LAC.
	AccessL2TP
)

// Options is the size of one run.
type Options struct {
	// Lines is the number of simulated subscriber lines.
	Lines int
	// Cycles is how many times every line comes up and goes down.
	Cycles int
	// Rate is how many lines BNG Blaster starts or stops in one second.
	Rate int
}

// ReadOptions reads the size of a run. An absent variable keeps its default.
// A value that is not a number in range is refused, because a run of another
// size than the one asked for would be reported as the one asked for.
func ReadOptions(lookup func(string) (string, bool)) (Options, error) {
	options := Options{Lines: defaultLines, Cycles: defaultCycles, Rate: defaultRate}
	for _, setting := range []struct {
		name    string
		target  *int
		maximum int
	}{
		{linesVariable, &options.Lines, maxLines},
		{cyclesVariable, &options.Cycles, maxCycles},
		{rateVariable, &options.Rate, maxRate},
	} {
		text, present := lookup(setting.name)
		if !present {
			continue
		}
		refusal := fmt.Errorf("%s=%q is not a number from 1 to %d", setting.name, text, setting.maximum)
		value, err := strconv.Atoi(text)
		if err != nil {
			return Options{}, refusal
		}
		if value < 1 {
			return Options{}, refusal
		}
		if value > setting.maximum {
			return Options{}, refusal
		}
		*setting.target = value
	}
	return options, nil
}

// Tunnel is the L2TP addressing of an AccessL2TP run.
type Tunnel struct {
	// Client is the address BNG Blaster answers for itself. It MUST differ
	// from the container's own address: the container's kernel would answer
	// packets for that one.
	Client netip.Prefix
	// Server is Ze's address.
	Server netip.Addr
}

type accessConfig struct {
	Interface string `json:"interface"`
	Type      string `json:"type"`
	VLANMode  string `json:"vlan-mode,omitempty"`
	Protocol  string `json:"authentication-protocol"`
	Group     int    `json:"l2tp-client-group-id,omitempty"`
	IPv6      bool   `json:"ipv6"`
}

type networkConfig struct {
	Interface string `json:"interface"`
	Address   string `json:"address"`
	Gateway   string `json:"gateway"`
}

type interfacesConfig struct {
	Network *networkConfig `json:"network,omitempty"`
	Access  []accessConfig `json:"access"`
}

type tunnelConfig struct {
	Group     int    `json:"group-id"`
	Name      string `json:"name"`
	Interface string `json:"network-interface"`
	Server    string `json:"server-address"`
	Secret    string `json:"secret"`
}

type sessionsConfig struct {
	Count          int `json:"count"`
	MaxOutstanding int `json:"max-outstanding"`
	StartRate      int `json:"start-rate"`
	StopRate       int `json:"stop-rate"`
}

type toggle struct {
	Enable bool `json:"enable"`
}

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type pppConfig struct {
	Authentication credentials `json:"authentication"`
	IPCP           toggle      `json:"ipcp"`
	IP6CP          toggle      `json:"ip6cp"`
}

type reconnectConfig struct {
	Reconnect bool `json:"reconnect"`
}

type accessLineConfig struct {
	CircuitID string `json:"agent-circuit-id"`
}

type blasterConfig struct {
	Interfaces interfacesConfig `json:"interfaces"`
	Sessions   sessionsConfig   `json:"sessions"`
	PPPoE      reconnectConfig  `json:"pppoe"`
	PPP        pppConfig        `json:"ppp"`
	AccessLine accessLineConfig `json:"access-line"`
	Tunnels    []tunnelConfig   `json:"l2tp-client,omitempty"`
}

// tunnelGroup joins the access section to the one L2TP client.
const tunnelGroup = 1

// Config renders the BNG Blaster configuration of one run. It carries no
// traffic: these scenarios check the control plane. IPv6 is off, because Ze
// serves subscribers IPv4 only and BNG Blaster counts a line as established
// only when every configured protocol is up.
//
// Each line carries its own circuit ID, as an access network adds it. Ze
// limits PPPoE discovery for each circuit when it sees one, and for the whole
// interface when it does not.
func Config(access Access, options Options, tunnel Tunnel) ([]byte, error) {
	config := blasterConfig{
		Sessions: sessionsConfig{Count: options.Lines, MaxOutstanding: 2 * options.Rate,
			StartRate: options.Rate, StopRate: options.Rate},
		// A home whose login fails tries again, as a real modem does. The
		// cycle then judges the final state, not the first attempt.
		PPPoE: reconnectConfig{Reconnect: true},
		PPP: pppConfig{Authentication: credentials{Username: Username, Password: Password},
			IPCP: toggle{Enable: true}},
		AccessLine: accessLineConfig{CircuitID: "ze-lab eth 0:{session-global}"},
	}
	line := accessConfig{Interface: labInterface, Protocol: "CHAP"}
	switch access {
	case AccessPPPoE:
		line.Type = "pppoe"
		// N:1 puts every line on one untagged segment, each with its own MAC.
		line.VLANMode = "N:1"
	case AccessL2TP:
		if !tunnel.Client.Addr().Is4() {
			return nil, errors.New("the L2TP lines need an IPv4 client prefix")
		}
		if !tunnel.Server.Is4() {
			return nil, errors.New("the L2TP lines need an IPv4 server address")
		}
		line.Type = "pppol2tp"
		line.Group = tunnelGroup
		config.Interfaces.Network = &networkConfig{Interface: labInterface,
			Address: tunnel.Client.String(), Gateway: tunnel.Server.String()}
		config.Tunnels = []tunnelConfig{{Group: tunnelGroup, Name: "bngblaster-lac",
			Interface: labInterface, Server: tunnel.Server.String(), Secret: TunnelSecret}}
	case AccessUnspecified:
		return nil, errors.New("the access type of the lines is not set")
	default:
		return nil, fmt.Errorf("access type %d is unknown", access)
	}
	config.Interfaces.Access = []accessConfig{line}
	return json.Marshal(config)
}

// Peer declares the BNG Blaster container. It starts idle: the checker starts,
// kills and starts the program again inside it. NET_ADMIN lets the program
// prepare its interface; its raw sockets need NET_RAW, a Docker default.
//
// Forwarding is off, because in an L2TP run the kernel sees packets for an
// address that only BNG Blaster owns, and would send them on.
func Peer(container string, host uint8) interoplab.PeerConfig {
	return interoplab.PeerConfig{
		Name: PeerName, Container: container, Image: ImageName, Host: host,
		Capabilities: []string{"NET_ADMIN"},
		Arguments:    PeerArguments(),
		Command:      []string{"infinity"},
		LogFiles:     []string{logPath},
	}
}

// PeerArguments answers the `docker create` arguments of the container.
func PeerArguments() []string {
	return []string{"--entrypoint", "sleep", "--sysctl", "net.ipv4.ip_forward=0"}
}

// LeaveOut says whether a whole-suite run on a host of architecture arch must
// leave scenario out, and writes one line to out when it does. The published
// image is amd64 only (Image), so on another host its pull would fail and take
// the rest of the suite with it. Selecting the scenario by name still runs it.
func LeaveOut(scenario, arch string, out io.Writer) bool {
	if arch == "amd64" {
		return false
	}
	var text textbuf.Buffer
	text.Str("interop: ").Str(scenario).Str(": LEFT OUT: the BNG Blaster image is amd64 only, and this host is ").
		Str(arch).Str(". Run it on an amd64 Linux host.\n")
	//nolint:errcheck // progress narration; the suite's report carries every verdict
	out.Write(text.Bytes())
	return true
}

// describe names a run in a progress line.
func (a Access) describe(lines int) string {
	var tb textbuf.Buffer
	tb.Int(int64(lines))
	switch a {
	case AccessPPPoE:
		tb.Str(" PPPoE lines")
	case AccessL2TP:
		tb.Str(" L2TP lines in one tunnel")
	case AccessUnspecified:
		tb.Str(" lines of an unset access type")
	}
	return tb.String()
}
