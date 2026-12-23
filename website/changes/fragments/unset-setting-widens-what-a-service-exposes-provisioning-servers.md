---
journal: unset-setting-widens-what-a-service-exposes 2026-12-22
topic: Security
---

## Before

An image server with no `listen-interface` answered on every address of the
router. A TFTP or DHCP server with none served nobody, and only a log line said
so.

A mistake in one of these three blocks, such as a password hash that is not a
bcrypt hash, stopped the whole of Ze from starting.

## After

Once enabled, the image, TFTP and DHCP servers must each name the interfaces
they listen on. Ze refuses a commit or a reload of a configuration that names
none, and `ze config validate` refuses it too.

Such a mistake no longer stops Ze from starting. That server stays down,
everything else runs, and the log and `ze doctor` give the fix. A value that the
setting's type does not allow, such as a TFTP `timeout` of 0, still stops the
start.

You can tie an interface name to one card, by its MAC address or its device
name. When that card is missing, the image and TFTP servers no longer answer on
another card that has the interface's name. They leave the interface unserved
and report it.

Before an upgrade, check each server you enabled and add the interface it
serves:

- `set service image-server listen-interface <interface>`
- `set service tftp-server listen-interface <interface>`
- `set service dhcp-server listen-interface <interface>`

Run the command once for each interface when a server has several. An
`allow-from` list does not replace it.

## Corrects

none

## Exposure

Exposed: a router with `service image-server` enabled and no `listen-interface`.
Anyone who could reach one of its addresses on the image server's port could
download what it served, without a login, unless a source access list or a
firewall refused them. With `ssh-username` and `ssh-password-hash` set, that
included a database that holds the password hash.

Not exposed: an image server that named its interfaces, and one that was not
enabled. The configuration that `ze-host install remote` writes names its
interface.

## Upstream

none

## Asked by

none
