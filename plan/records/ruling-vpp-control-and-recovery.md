# VPP: who controls it, how it comes back, and settings for every backend

Thomas, 2026-12-24 (voice-transcribed), answering the open choices of
`spec-vpp-failure-lifecycle` and `spec-pppoe-vpp-dataplane`.

First message:

> For free we should not allow a configuration settings where there is BGP set
> up and the underlying IP is being removed. But yes, if it happen we should
> manage it. They will always have full control of VPP, it's one of the
> requirements to accept when you use Ze and VPP. Investigate more five. We
> shouldn't have VPP-specific settings if we can express it generically for all
> backends for 6.

Second message, after a report on choice 5 that proposed a wait of 60 s that
doubles to 10 minutes, and a question on a VPP that Ze did not start:

> For five, we need a maximum. As long as the log are the duplicating entries.
> The exponential back of proposed works. What I mean by sentence is if a user
> is accepting to have VPPNZ and they decide to start VPP themselves, for
> example Linux systemd and things like that, and we don't control it, in that
> case they should accept that we will take control of the restart of the
> software if it crashes. We should not accept a solution where we don't have a
> starting mechanism we control or understand. So for example, we should
> implement direct spawning from Z and another one would be systemd running it on
> the service on the box and we can control both. The systemd will be probably
> more useful in the case where it's the index server and the spawning ourself
> will be required when we run the appliance.

Third message, after a review that said the systemd choice contradicts the
decision that Ze starts only its own VPP:

> No, you are misrecording my intention. The Z should control how VPP runs and
> starts. It may not have to start itself, it may delegate the starting to
> systemd. On Ubuntu we may accept, for example, to use the provided VPP by the
> OS. On the appliance we will have to provide our own. We may also decide that
> we want to provide our own copy because we patch it and therefore not accept
> it. So I don't know if we patch it or not. If we patch it, we should not
> accept the built-in of the OS. However, we may accept the management to be
> done by systemd.

Fourth message, on a review that proposed a short wait before Ze stops a
session whose local address went away:

> Yes, if you bond an interface, I think you may be able to keep BGP alive. I
> think what should happen is we should not re-establish BGP if he lose its
> established state, if the IP is removed. And every time we add our move
> interfaces, we should check the BGP peers to see if some of them should be
> moved back from dormant state to a normal state.

Fifth message, on the log of a VPP that keeps failing (the first failure, each
change of state, and the number of attempts when it recovers): "On the log, we
agree."

Sixth message:

> The doubling should to have a maximum as well because we don't want the time
> to be too long between try.

Seventh message, after the answer that Ze does patch VPP:

> As we patch VPP in that case, we should refuse to use OS VPP and require ours.
> We could have the same systemd install script for VPP that we use for
> installing Z to ensure that it works. We could have the VP binary added as
> embedded file system into the Z binary so it can be extracted on the file
> system set up next to Ze. Which will allow to only deploy still one file when
> we install, but on runtime it will be two. And we should be able to check that
> the VPP binary hash is what we expect. So we could use effectively an hash we
> store on the embedded file system as well with the VPP to check that the one
> running is the one we want.

The embedding reverses the decision of 2026-11-28 that nothing is embedded in
the `ze` program (`docs/research/vpp-deployment-reference.md`). He was told so
and asked to confirm. His two next messages build on the embedding:

> We can install VPP as the user, so we have the right to modify it later on. I
> believe it's also possible to give the user the right to restart service which
> will mean that we don't have any problem of right after the installation.

> VPP should only be installed if the configuration is used.

And on VPP running as Ze's user rather than as root:

> With systemd we can make sure that the permissions are correct for the program
> to run even if the files are owned by Z.

And on a machine without Ze's VPP:

> Yes, if the user doesn't install our VPP, we refuse to run the backend.

Asked whether this changes the decision of 2026-11-23, by which Ze reports a VPP
it does not recognise and keeps working with it:

> Yes, correct. We changed the requirement because the patching situation of VPP
> changed and is probably going to get more patched. Therefore, we cannot make
> sure the software works if it's not our version.

Told that a DEB or RPM install may raise a question, because root owns the folder
of `ze` there and Ze's user cannot write VPP into it:

> On Debian or RPM or all other things we want to keep the same single binary and
> use a Debian install steps to set up the system.

"For free" is "for three", "VPPNZ" is "VPP and Ze", "Z" is "Ze", "the index
server" is "a Linux server".

## What was settled

- **BGP and its local address.** A commit that removes an address BGP uses is
  refused. When the address goes away in another way, Ze does not stop the
  session. If the session then leaves Established, the peer is dormant: Ze does
  not try to establish it. Each time an interface is added or moved, Ze looks at
  the dormant peers and brings back each one whose address is there again.
- **Control of VPP.** Ze starts VPP in one of two ways that it controls: it
  spawns the process itself, as the appliance needs, or it drives a systemd
  unit, as a Linux server needs. A configuration with neither is refused. An
  operator who starts VPP themselves accepts that Ze takes over its restart when
  it crashes.
- **Who starts it and which VPP it is are two questions.** Ze controls how VPP
  runs and starts, and may leave the starting to systemd. Which VPP runs depends
  on the patches: while Ze patches VPP, the VPP of the operating system is not
  accepted. The appliance always carries Ze's own.
- **How VPP reaches a Linux server.** The `ze` program carries Ze's VPP and the
  hashes of its files. Ze writes VPP to disk, as the user Ze runs as, only when
  the configuration uses VPP. Ze checks the hashes. The installation gives that
  user the right to control the VPP service.
- **Packages.** A DEB, an RPM and every other package carry the same single `ze`
  program, with VPP inside it. The install steps of the package set up the
  system.
- **Return after repeated crashes.** The interfaces wait before they return. The
  wait starts at 60 s, doubles, and has a maximum of 10 minutes.
- **Time between two tries to start VPP.** It doubles, and it has a maximum that
  is not long. The value is not his: an agent proposed 60 s, in place of the 30 s
  before a withdrawal and 300 s after it of the design.
- **Subscriber rate.** One setting for every backend, and none that names VPP.

## How Ze chooses the way it starts VPP (2026-12-28)

Asked by an agent, because `vpp external` goes away: how does Ze choose between
the two ways to start VPP? The agent gave three options.

1. Ze detects it.
2. The operator must write it in the configuration.
3. Ze detects it, and a setting can override the detection.

Thomas selected option 1. He wrote no words of his own, so there is nothing to
quote. The agent's text of the option he selected was:

- `vpp { enabled true; }` stays enough, with no new setting.
- Each kind of host has one method that works, so a setting could only repeat
  it or be wrong.
- `show vpp` reports which method is in use.
- The cost: the configuration itself does not say how VPP starts.

What follows from the selection:

- The systemd unit starts VPP on a host that runs systemd. Ze starts VPP itself
  on the appliance, in a container, and on a host without systemd.
- This narrows no earlier decision. On each host Ze still has a way of its own
  to start VPP.

## What a new Ze does with the VPP of an older Ze (2026-12-28)

Asked by an agent: the operator upgrades Ze on a server. The VPP that the
previous Ze release started still runs and carries traffic, and its files differ
from the ones the new Ze ships. What should the new Ze do with it? The decisions
of 2026-12-24 did not say whether such a VPP is Ze's own.

Thomas selected the option "Restart it once". He wrote no words of his own, so
there is nothing to quote. The agent's text of the option he selected was:

- An older Ze's VPP counts as Ze's own. Ze stops it and starts the new release's
  VPP.
- The cost is one outage of all VPP traffic at the upgrade, and PPPoE
  subscribers redial.
- Ze must first prove an earlier Ze release started it; that proof still has to
  be designed.

The option he turned down: report it in `ze doctor`, neither use nor stop it, and
wait for an operator.

What follows from the selection:

- A VPP that Ze cannot prove to be from another Ze release stays a VPP that is
  not Ze's own. Ze does not use it and does not stop it.
- Ze never works with the older VPP before it stops it: the decision of
  2026-12-24 on a VPP that is not Ze's version still holds.

An agent's reading, not part of what he selected: the same rule holds after a
downgrade, for a VPP that a newer Ze release started.

## An agent's reading, not Thomas's words

- "As long as the log are the duplicating entries" was read as: the log does not
  repeat the same entry at each attempt. His fifth message agrees.
- The embedding is taken as confirmed for a Linux server, because he built on it.
  The appliance keeps VPP as files of its image, as decided on 2026-11-28: he
  was told so and did not object.
- "Install VPP as the user" is read with one condition, which is an agent's: a
  VPP whose files Ze's user can change must not run as root, or whoever takes
  over Ze gets root. VPP v26.06 was run as user 1000 on 2026-12-24 with only
  CAP_NET_ADMIN, CAP_NET_RAW and CAP_IPC_LOCK, in a container with access to
  `/dev/net/tun` and `/dev/vhost-net`: it started, made a tap, a loopback and its
  linux-cp pair. A network card, hugepages and forwarding were not tried.
- "Set up the system" is read as: the install steps, which run as root, make the
  user, the systemd units, the right to control the VPP unit, and the place where
  Ze's user writes VPP. Thomas did not name that place.
- "Add our move interfaces" is read as "add or move interfaces", and an address
  that returns to an interface already there counts too.
- The ruling of 2026-11-23 on a process that is not in the configured unit
  (reported, never killed for that reason) still holds for Ze's own VPP while it
  works. When it fails, Ze ends it and starts VPP in the configured way. A VPP
  that is not Ze's own is not used at all.
- The wait goes back to 60 s once VPP has run for 10 minutes. The proposal said
  so, and he answered that it works.
