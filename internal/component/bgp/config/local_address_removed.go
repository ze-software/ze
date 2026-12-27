// Design: docs/architecture/bgp/interface-event-reactions.md -- a commit and the local addresses that BGP uses
// Related: register_local_address.go -- init, which registers the check
// Related: register_interface_use.go -- localAddressUses, the values that are judged

package bgpconfig

import (
	"errors"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/configtext"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// localAddressVerifierName names verifyLocalAddressKept among the candidate
// verifiers.
const localAddressVerifierName = "bgp-local-address"

// codeLocalAddressRemoved is the diagnostic code of a refusal of
// verifyLocalAddressKept. register_doctor_codes.go registers its explanation.
const codeLocalAddressRemoved = "config-bgp-local-address-removed"

// interfaceSection is the config container whose lists are interface kinds.
const interfaceSection = "interface"

// uncheckedAddresses starts the refusal of a commit that cannot be judged.
const uncheckedAddresses = "bgp: the local addresses of this commit could not be checked"

// verifyLocalAddressKept refuses a commit that takes a local address away from a
// BGP value that names it in any BGP block (default or named network instance):
// an address that an interface of that block's network instance has in previous,
// and that none of that instance has in candidate. Every such value is in the
// answer.
//
// It is registered with config.RegisterCandidateVerifier, so each commit and
// each reload calls it. It reads the BGP values of candidate alone, so a commit
// that also removes or changes the value is accepted. An address that no
// interface had before is accepted too, because this commit does not remove it.
func verifyLocalAddressKept(previous, candidate map[string]any) error {
	before, after := config.PluginConfigMap(previous), config.PluginConfigMap(candidate)
	groups := localAddressUsesByInstance(after)
	// refuse-by-default: guards localAddressJudge -- a configuration whose BGP names no local address can lose none.
	if len(groups) == 0 {
		return nil
	}
	// refuse-by-default: guards localAddressJudge -- with no previous interface section nothing is removed: previous is nil for one file, the start of the daemon and a return to an earlier configuration.
	if _, held := before[interfaceSection]; !held {
		return nil
	}
	kinds, err := config.ListsUnder(interfaceSection)
	if err != nil {
		return refusedLocalAddress(opererr.Wrap(err, uncheckedAddresses,
			"the compiled interface schema is unavailable, so a commit could remove an address that BGP uses", "ze doctor"))
	}
	// A previous list of instances that cannot be read counts as none. Each
	// interface is then in the default instance, so the check can refuse too much
	// and never too little.
	oldInstances, _ := ni.ParseMap(before)
	newInstances, err := ni.ParseMap(after)
	if err != nil {
		return refusedLocalAddress(opererr.Wrap(err, uncheckedAddresses,
			"the network instances say which interfaces BGP can use, and they cannot be read",
			"correct the block network of this configuration"))
	}
	var refusals []error
	for i := range groups {
		g := &groups[i]
		scope := "no other interface of network instance " + g.instance
		if g.instance == ni.DefaultName {
			scope = "no other interface"
			if len(newInstances.Named()) > 0 {
				scope = "no other interface of the default network instance"
			}
		}
		judge := localAddressJudge{
			before: ni.AddressesOf(g.instance, oldInstances, before, kinds),
			after:  ni.AddressesOf(g.instance, newInstances, after, kinds),
			scope:  scope,
		}
		for j := range g.uses {
			if refusal := judge.refusal(&g.uses[j]); refusal != nil {
				refusals = append(refusals, refusedLocalAddress(refusal))
			}
		}
	}
	return errors.Join(refusals...)
}

// refusedLocalAddress puts codeLocalAddressRemoved on a refusal. Its text stays
// the refusal's own.
func refusedLocalAddress(refusal *opererr.Error) error {
	return &config.CodedError{Code: codeLocalAddressRemoved, Err: refusal}
}

// localAddressJudge compares the addresses of the interfaces before and after
// one commit.
type localAddressJudge struct {
	before, after *ni.InstanceAddresses
	// scope starts the end of the first line, "<scope> has it".
	scope string
}

// refusal answers why the commit cannot be accepted for use, and nil when the
// commit does not remove its address.
func (j *localAddressJudge) refusal(use *localAddressUse) *opererr.Error {
	// refuse-by-default: guards verifyLocalAddressKept -- 0.0.0.0 and :: mean every address of the router, so no interface has to have them.
	if use.address.IsUnspecified() {
		return nil
	}
	lost := j.before.Holders(use.address)
	// refuse-by-default: guards verifyLocalAddressKept -- no interface of the previous configuration had the address, so this commit does not remove it.
	if len(lost) == 0 {
		return nil
	}
	// refuse-by-default: guards verifyLocalAddressKept -- an interface still has the address, so BGP can still use it.
	if len(j.after.Holders(use.address)) > 0 {
		return nil
	}
	var problem textbuf.Buffer
	problem.Str(use.path).Str(": this commit removes ").Str(use.text).Str(" from ")
	for i := range lost {
		if i > 0 {
			problem.Str(" and ")
		}
		j.writePlace(&problem, &lost[i])
	}
	problem.Str(", and ").Str(j.scope).Str(" has it")
	why, fix := use.whyAndFix()
	return opererr.New(problem.String(), why, fix)
}

// writePlace writes where the address was, and in parentheses what the commit
// does to that interface when the address is not all that goes.
func (j *localAddressJudge) writePlace(b *textbuf.Buffer, holder *ni.AddressHolder) {
	if holder.Path == "" {
		b.Str("interface ").Str(configtext.QuoteCommandWord(holder.Interface))
	} else {
		b.Str(holder.Path)
	}
	entry := configtext.QuoteCommandWord(holder.Entry)
	unit := configtext.QuoteCommandWord(holder.Unit)
	fate, movedTo := j.after.Fate(*holder)
	switch fate {
	case ni.HolderKept:
	case ni.HolderInterfaceDeleted:
		b.Str(" (it deletes ").Str(entry).Byte(')')
	case ni.HolderInterfaceDisabled:
		b.Str(" (it disables ").Str(entry).Byte(')')
	case ni.HolderUnitDeleted:
		b.Str(" (it deletes unit ").Str(unit).Str(" of ").Str(entry).Byte(')')
	case ni.HolderUnitDisabled:
		b.Str(" (it disables unit ").Str(unit).Str(" of ").Str(entry).Byte(')')
	case ni.HolderMoved:
		b.Str(" (it moves ").Str(configtext.QuoteCommandWord(holder.Interface)).Str(" to network instance ").Str(movedTo).Byte(')')
	case ni.HolderFateUnspecified:
		panic("BUG: bgp: the unit of an address has no fate")
	default:
		panic("BUG: bgp: the unit of an address has an unknown fate")
	}
}

// whyAndFix answers what BGP loses with the address, and the commands that let
// the commit pass.
func (u *localAddressUse) whyAndFix() (why, fix string) {
	var reason, command textbuf.Buffer
	command.Str("keep the address on an interface, or change the ")
	set := func(owner string) *textbuf.Buffer {
		return command.Str(owner).Str(` in the same commit: "set `).Str(u.path).Str(` <address>" or "`)
	}
	switch u.kind {
	case localAddressPeer:
		reason.Str("the BGP session of ").Str(u.name).Str(" uses this address and could not come back without it")
		set("peer").Str("delete ").Str(u.owner).Byte('"')
	case localAddressGroup:
		reason.Str("the BGP sessions of group ").Str(u.name).Str(" use this address and could not come back without it")
		set("group").Str("set ").Str(u.path).Str(` auto"`)
	case localAddressLinkLocal:
		reason.Str("BGP announces this address with the IPv6 routes of ").Str(u.name).
			Str(" as their link-local next hop, and traffic to it would be lost")
		set("next hop").Str("delete ").Str(u.path).Byte('"')
	case localAddressAggregate:
		reason.Str("BGP can need this address as the next hop of ").Str(u.name).
			Str(", and does not announce the prefix when the router does not have it")
		set("next hop").Str("delete ").Str(u.path).Byte('"')
	case localAddressUnspecified:
		panic("BUG: bgp: a local address has no kind")
	default:
		panic("BUG: bgp: a local address has an unknown kind")
	}
	return reason.String(), command.String()
}
