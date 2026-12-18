# Ruling: a BGP TCP-MD5 password is bound to the peer's own address, and `connection md5 ip` is removed

- **Date:** 2026-12-18
- **Owner:** Thomas Mangin
- **Context:** The leaf `connection md5 ip` bound the TCP-MD5 password of a peer to another address than its `remote ip`. RFC 2385 Section 2.0 puts the source and destination address of each segment in the digest, and the kernel looks the password up by the address of the other end. With another address in the leaf, Ze dialed the peer unsigned and accepted an unsigned connection from it, although the peer had a password.

## Decision

The main session asked Thomas whether `connection md5 ip` should stay an option. It showed him that:

- the leaf did something useful in one setup only: a peer that Ze does not dial, on a local address and port of its own, whose neighbor connects from the address in the leaf
- `remote ip` set to that address gives the same result there, with one setting less
- both configurations of the repository that used the leaf named the local address, as the ExaBGP option `md5-ip` does, so a session with them would have had no signature

It recommended that the leaf is removed before the first release. Thomas answered yes.

## What this requires

1. The leaf is gone for a peer, a group and a dynamic group. `connection md5 password` stays.
2. Ze is pre-release, so nothing converts or recognizes the leaf: a configuration that has it is refused as one with any unknown key is.
3. A password is always bound to the peer's own address. A neighbor that connects from another address is configured with that address as `remote ip`.
4. The ExaBGP option `md5-ip` is not this leaf. It is the local address of the session, and the ExaBGP migration owns it.
