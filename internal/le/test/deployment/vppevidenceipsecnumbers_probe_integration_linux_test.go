//go:build integration && linux

// Design: docs/architecture/testing/interop.md -- what a real VPP answers about IPsec SPD and SA numbers
// Related: vppevidenceipsecnumbers.go -- the scenario step that starts this program and judges its answers
package testdeployment

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"math"
	"net"
	"os"
	"slices"
	"testing"
	"time"

	"go.fd.io/govpp/api"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/ipsec"
	"go.fd.io/govpp/binapi/ipsec_types"
	"go.fd.io/govpp/binapi/tunnel_types"

	"github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane/vpp/binapi/feature"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var vppIPsecNumbers = flag.Bool("vpp-ipsec-numbers", false, "ask the running VPP how it treats the numbers of IPsec SPDs and SAs")

// Ze's numbers end at 1999999999. These are above them and below 2147483648, from where
// the CLI of VPP prints a number as a negative one.
const (
	numbersSPD       uint32 = 2000000001
	numbersSecondSPD uint32 = 2000000002
	numbersSA        uint32 = 2000000001
	numbersUnknown   uint32 = 2000000009

	numbersAnyProtocol = 255
)

// TestVPPIPsecNumbersProbe asks the VPP of the deployment scenario `ipsec`. It writes each
// answer and judges none: judgeVPPNumbers does, where a unit test can reach it.
//
// VALIDATES: the five Facts rows of 2027-01-01 on SPD and SA numbers, on a real VPP.
// PREVENTS: an IPsec backend that relies on what somebody read and nobody ran.
func TestVPPIPsecNumbersProbe(t *testing.T) {
	if !*vppIPsecNumbers {
		t.Skip("launched by the deployment scenario ipsec beside a running VPP")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	conn := vppSRv6ManagedConnect(t, ctx)
	defer conn.Disconnect()
	ch, err := conn.NewAPIChannel()
	if err != nil {
		t.Fatalf("open a channel to VPP: %v", err)
	}
	defer ch.Close()
	ch.SetReplyTimeout(5 * time.Second)

	p := &numbersProbe{t: t, ch: ch}
	p.askSPDNumbers()
	p.askSANumbers()
	p.askNamedSA()
	p.askDeletedSPD()
	p.askDeadBinding()
	p.removeAll()
}

// numbersProbe asks one VPP. NOT safe for concurrent use.
type numbersProbe struct {
	t  *testing.T
	ch api.Channel
}

func (p *numbersProbe) askSPDNumbers() {
	p.say("spd-add", p.spd(true, numbersSPD))
	p.say("spd-listed", yesNo(p.holdsSPD(numbersSPD)))
	p.say("spd-add-in-use", p.spd(true, numbersSPD))
	p.say("spd-delete-unknown", p.spd(false, numbersUnknown))
	p.say("spd-add-zero", p.spd(true, 0))
	p.say("spd-add-last", p.spd(true, math.MaxUint32))
	p.say("spd-delete", p.spd(false, numbersSPD))
	p.say("spd-listed-after-delete", yesNo(p.holdsSPD(numbersSPD)))
	p.say("spd-add-after-delete", p.spd(true, numbersSPD))
}

// askSANumbers runs beside the SPD numbersSPD, so that one number serves both lists.
func (p *numbersProbe) askSANumbers() {
	p.say("sa-add", p.addSA(numbersSA, 0x0a000001))
	p.say("sa-listed", yesNo(p.holdsTheSA()))
	p.say("sa-add-in-use", p.addSA(numbersSA, 0x0a000002))
	p.say("sa-delete-unknown", p.deleteSA(numbersUnknown))
	p.say("sa-add-zero", p.addSA(0, 0x0a000003))
	p.say("sa-add-last", p.addSA(math.MaxUint32, 0x0a000004))
	p.say("sa-delete", p.deleteSA(numbersSA))
	p.say("sa-listed-after-delete", yesNo(p.holdsTheSA()))
	p.say("sa-add-after-delete", p.addSA(numbersSA, 0x0a000005))
}

func (p *numbersProbe) askNamedSA() {
	p.say("named-entry-add", p.tunnelEntry(true))
	p.say("named-sa-delete", p.deleteSA(numbersSA))
	p.say("named-sa-listed", yesNo(p.holdsTheSA()))
	p.say("named-sa-add", p.addSA(numbersSA, 0x0a000006))
	p.say("named-entry-delete", p.tunnelEntry(false))
	p.say("named-sa-listed-after-entry", yesNo(p.holdsTheSA()))
	p.say("named-sa-add-after-entry", p.addSA(numbersSA, 0x0a000007))
}

func (p *numbersProbe) askDeletedSPD() {
	p.say("kept-entry-add", p.tunnelEntry(true))
	p.say("kept-spd-delete", p.spd(false, numbersSPD))
	p.say("kept-sa-delete", p.deleteSA(numbersSA))
	p.say("kept-sa-listed", yesNo(p.holdsTheSA()))
	p.say("kept-sa-delete-again", p.deleteSA(numbersSA))
	p.say("kept-sa-listed-at-last", yesNo(p.holdsTheSA()))
}

func (p *numbersProbe) askDeadBinding() {
	first := p.addInterface("interface-add")
	p.say("interface-spd-add", p.spd(true, numbersSPD))
	p.say("interface-second-spd-add", p.spd(true, numbersSecondSPD))
	p.sayFeatures(vppFeaturesUnbound, first)
	p.say("bind", p.bind(true, first, numbersSPD))
	p.sayFeatures(vppFeaturesBound, first)
	p.say("bind-same-spd", p.bind(true, first, numbersSPD))
	p.say("bind-second-spd", p.bind(true, first, numbersSecondSPD))
	p.say("interface-delete", p.deleteInterface(first))
	p.say("unbind-without-interface", p.bind(false, first, numbersSPD))

	again := p.addInterface("interface-add-again")
	p.say("interface-same-number", yesNo(again == first))
	p.say("dead-binding-listed", yesNo(p.listedAsBound(again)))
	p.sayFeatures(vppFeaturesDead, again)
	p.say("dead-bind", p.bind(true, again, numbersSPD))
	p.say("dead-unbind", p.bind(false, again, numbersSPD))
	p.say("bind-again", p.bind(true, again, numbersSPD))
	p.sayFeatures(vppFeaturesAgain, again)

	// The binding goes before the interface, or it would be a dead one for the next
	// interface of the scenario.
	if code := p.bind(false, again, numbersSPD); code != vppAnswerDone {
		p.t.Errorf("remove the last binding: VPP answers %d", code)
	}
	if code := p.deleteInterface(again); code != vppAnswerDone {
		p.t.Errorf("remove the last interface: VPP answers %d", code)
	}
}

// removeAll takes out what the questions left, and reports what VPP still lists. Nothing
// else put an SPD or an SA in this VPP.
func (p *numbersProbe) removeAll() {
	for _, id := range p.spds() {
		p.spd(false, id)
	}
	for _, id := range p.sas() {
		p.deleteSA(id)
	}
	p.say("left-spds", int64(len(p.spds())))
	p.say("left-sas", int64(len(p.sas())))
}

func (p *numbersProbe) say(name string, answer int64) {
	p.t.Helper()
	var tb textbuf.Buffer
	line := tb.Str(vppNumbersPrefix).Byte(' ').Str(name).Byte('=').Int(answer).Byte('\n').String()
	if _, err := os.Stdout.WriteString(line); err != nil {
		p.t.Fatalf("write the answer %s: %v", name, err)
	}
}

func yesNo(yes bool) int64 {
	if yes {
		return vppYes
	}
	return vppNo
}

// ask sends one request and answers the code of VPP. Anything else than a code ends the
// probe, because the answers after it would mean nothing.
func (p *numbersProbe) ask(request, reply api.Message) int64 {
	p.t.Helper()
	err := p.ch.SendRequest(request).ReceiveReply(reply)
	if err == nil {
		return vppAnswerDone
	}
	// GoVPP gives the code of a refusal as an error.
	code, refused := errors.AsType[api.VPPApiError](err)
	if !refused {
		p.t.Fatalf("%s: %v", request.GetMessageName(), err)
	}
	return int64(code)
}

func (p *numbersProbe) spd(add bool, id uint32) int64 {
	p.t.Helper()
	return p.ask(&ipsec.IpsecSpdAddDel{IsAdd: add, SpdID: id}, &ipsec.IpsecSpdAddDelReply{})
}

func (p *numbersProbe) addSA(id, spi uint32) int64 {
	p.t.Helper()
	key := bytes.Repeat([]byte{0x5a}, 32)
	return p.ask(&ipsec.IpsecSadEntryAddDelV3{IsAdd: true, Entry: ipsec_types.IpsecSadEntryV3{
		SadID:              id,
		Spi:                spi,
		Protocol:           ipsec_types.IPSEC_API_PROTO_ESP,
		CryptoAlgorithm:    ipsec_types.IPSEC_API_CRYPTO_ALG_AES_GCM_256,
		CryptoKey:          ipsec_types.Key{Length: uint8(len(key)), Data: key},
		IntegrityAlgorithm: ipsec_types.IPSEC_API_INTEG_ALG_NONE,
		Flags:              ipsec_types.IPSEC_API_SAD_FLAG_IS_TUNNEL,
		Tunnel:             tunnel_types.Tunnel{Src: numbersAddress("192.0.2.1"), Dst: numbersAddress("198.51.100.1")},
		Salt:               1,
	}}, &ipsec.IpsecSadEntryAddDelV3Reply{})
}

func (p *numbersProbe) deleteSA(id uint32) int64 {
	p.t.Helper()
	return p.ask(&ipsec.IpsecSadEntryAddDelV3{Entry: ipsec_types.IpsecSadEntryV3{SadID: id}}, &ipsec.IpsecSadEntryAddDelV3Reply{})
}

// tunnelEntry adds or deletes the one SPD entry of the probe, which names the SA numbersSA.
func (p *numbersProbe) tunnelEntry(add bool) int64 {
	p.t.Helper()
	return p.ask(&ipsec.IpsecSpdEntryAddDelV2{IsAdd: add, Entry: ipsec_types.IpsecSpdEntryV2{
		SpdID:              numbersSPD,
		Priority:           10,
		IsOutbound:         true,
		SaID:               numbersSA,
		Policy:             ipsec_types.IPSEC_API_SPD_ACTION_PROTECT,
		Protocol:           numbersAnyProtocol,
		LocalAddressStart:  numbersAddress("10.0.3.0"),
		LocalAddressStop:   numbersAddress("10.0.3.255"),
		RemoteAddressStart: numbersAddress("10.0.4.0"),
		RemoteAddressStop:  numbersAddress("10.0.4.255"),
		LocalPortStop:      math.MaxUint16,
		RemotePortStop:     math.MaxUint16,
	}}, &ipsec.IpsecSpdEntryAddDelV2Reply{})
}

func numbersAddress(text string) ip_types.Address {
	return ip_types.NewAddress(net.ParseIP(text).To4())
}

func (p *numbersProbe) bind(add bool, number interface_types.InterfaceIndex, id uint32) int64 {
	p.t.Helper()
	return p.ask(&ipsec.IpsecInterfaceAddDelSpd{IsAdd: add, SwIfIndex: number, SpdID: id}, &ipsec.IpsecInterfaceAddDelSpdReply{})
}

// addInterface makes a loopback and answers its number. Without one the questions that
// follow have no interface to ask about, so a refusal ends the probe.
func (p *numbersProbe) addInterface(name string) interface_types.InterfaceIndex {
	p.t.Helper()
	reply := &interfaces.CreateLoopbackReply{}
	code := p.ask(&interfaces.CreateLoopback{}, reply)
	p.say(name, code)
	if code != vppAnswerDone {
		p.t.Fatalf("VPP refuses a loopback with %d", code)
	}
	return reply.SwIfIndex
}

func (p *numbersProbe) deleteInterface(number interface_types.InterfaceIndex) int64 {
	p.t.Helper()
	return p.ask(&interfaces.DeleteLoopback{SwIfIndex: number}, &interfaces.DeleteLoopbackReply{})
}

// sayFeatures asks for each IPsec feature of the interface. A refusal of the question is
// reported with its code, which is neither yes nor no.
func (p *numbersProbe) sayFeatures(when string, number interface_types.InterfaceIndex) {
	p.t.Helper()
	for _, one := range vppIPsecFeatures {
		reply := &feature.FeatureIsEnabledReply{}
		answer := p.ask(&feature.FeatureIsEnabled{ArcName: one.arc, FeatureName: one.name, SwIfIndex: number}, reply)
		if answer == vppAnswerDone {
			answer = yesNo(reply.IsEnabled)
		}
		p.say(featureAnswerName(when, one), answer)
	}
}

func (p *numbersProbe) holdsSPD(id uint32) bool {
	p.t.Helper()
	return slices.Contains(p.spds(), id)
}

func (p *numbersProbe) spds() []uint32 {
	p.t.Helper()
	request := p.ch.SendMultiRequest(&ipsec.IpsecSpdsDump{})
	var held []uint32
	for {
		details := &ipsec.IpsecSpdsDetails{}
		last, err := request.ReceiveReply(details)
		if err != nil {
			p.t.Fatalf("list the SPDs: %v", err)
		}
		if last {
			return held
		}
		held = append(held, details.SpdID)
	}
}

func (p *numbersProbe) holdsTheSA() bool {
	p.t.Helper()
	return slices.Contains(p.sas(), numbersSA)
}

func (p *numbersProbe) sas() []uint32 {
	p.t.Helper()
	request := p.ch.SendMultiRequest(&ipsec.IpsecSaV5Dump{SaID: math.MaxUint32})
	var held []uint32
	for {
		details := &ipsec.IpsecSaV5Details{}
		last, err := request.ReceiveReply(details)
		if err != nil {
			p.t.Fatalf("list the SAs: %v", err)
		}
		if last {
			return held
		}
		held = append(held, details.Entry.SadID)
	}
}

func (p *numbersProbe) listedAsBound(number interface_types.InterfaceIndex) bool {
	p.t.Helper()
	request := p.ch.SendMultiRequest(&ipsec.IpsecSpdInterfaceDump{})
	bound := false
	for {
		details := &ipsec.IpsecSpdInterfaceDetails{}
		last, err := request.ReceiveReply(details)
		if err != nil {
			p.t.Fatalf("list the bound interfaces: %v", err)
		}
		if last {
			return bound
		}
		if details.SwIfIndex == number {
			bound = true
		}
	}
}
