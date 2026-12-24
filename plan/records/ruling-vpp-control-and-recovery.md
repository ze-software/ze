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

"For free" is "for three", "VPPNZ" is "VPP and Ze", "Z" is "Ze", "the index
server" is "a Linux server".

## What was settled

- **BGP and its local address.** A commit that removes an address BGP uses is
  refused. When the address goes away in another way, Ze handles it.
- **Control of VPP.** Ze starts VPP in one of two ways that it controls: it
  spawns the process itself, as the appliance needs, or it drives a systemd
  unit, as a Linux server needs. A configuration with neither is refused. An
  operator who starts VPP themselves accepts that Ze takes over its restart when
  it crashes.
- **Return after repeated crashes.** The interfaces wait before they return. The
  wait starts at 60 s, doubles, and has a maximum of 10 minutes.
- **Subscriber rate.** One setting for every backend, and none that names VPP.

## An agent's reading, not Thomas's words

- "As long as the log are the duplicating entries" is read as: the log does not
  repeat the same entry at each attempt.
- The ruling of 2026-11-23 on a process that is not in the configured unit
  (reported, never killed for that reason) still holds while that process works.
  When it fails, Ze ends it and starts VPP in the configured way.
- The wait goes back to 60 s once VPP has run for 10 minutes. The proposal said
  so, and he answered that it works.
