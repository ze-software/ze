# Linux serial console: the `console=` kernel command line option

## Meta

| Field | Value |
|-------|-------|
| Spec | Linux kernel documentation, `Documentation/admin-guide/serial-console.rst` |
| Title | Linux Serial Console |
| Author | The Linux kernel developers (the file is signed by Miquel van Smoorenburg, 11-Jun-2000) |
| Status | Kernel documentation of the Linux serial console and its kernel command line option, not an IETF document |
| Licence | GPL-2.0. The file carries no `SPDX-License-Identifier` line of its own, so the kernel's licence applies: `COPYING` at the same tag says "The Linux Kernel is provided under: SPDX-License-Identifier: GPL-2.0 WITH Linux-syscall-note" and "All contributions to the Linux Kernel are subject to this COPYING file.", and `Documentation/process/license-rules.rst` at the same tag says "The license described in the COPYING file applies to the kernel source as a whole, though individual source files can have a different license which is required to be compatible with the GPL-2.0". The licence text `COPYING` names, `LICENSES/preferred/GPL-2.0` at the same tag, is `standards/linux/full/linux-serial-console.GPL-2.0` |
| Authoritative URL | https://git.kernel.org/pub/scm/linux/kernel/git/torvalds/linux.git/tree/Documentation/admin-guide/serial-console.rst?h=v7.3 |
| Source revision | Linux v7.3, commit c03c1a14507dfaf8b856c2608f9ac216021fc222 |
| Source capture | verbatim |
| Enrolment | enrolled |
| Enrolment reason | The appliance builder writes the serial `console=` argument of every image and of the ISO installer, and a hardware model states that value (plan/post-release/features/spec-onie-1-hardware-model.md). The document writes one lowercase "must", which the extraction walk maps; the other rows state the option's form in indicative prose and are declared unsourced. No Ze code checks a console value against this form yet, so each row is a gap. |
| Implementation | ze |
| Implementation reason | Ze's Go writes the value the kernel reads: `isoKernelConsoleArgs` (internal/appliance/cmd_iso.go) writes the ISO installer's `console=` arguments, and the image's comes from the instance config's `SerialConsole`, which the vendored gokrazy packer writes into `/cmdline.txt`. The Linux serial core and its 8250 driver are the other side of the contract, the reader at boot, and are not Ze's code. |
| Support | drafts |
| Support area | Serial console argument (appliance hardware models) |
| Use cases | - |
| Optional use cases | - |

**Purpose:** the document says how to select a serial port as the kernel's
console from the kernel command line, and how the kernel picks the console
`/dev/console` opens when several are named.

**Scope:** the form of a serial `console=` value, which Ze writes. What the
kernel's parser does with a value outside that form (`console_setup`,
`uart_parse_options`, `uart_set_options`, the 8250 driver's speed range) is
code, not this document, and is recorded as facts on
`docs/architecture/appliance/gokrazy-build-pins.md` ("Facts").

## The console option

The document gives the option as `console=device,options`.

| Part | The document says | Rows |
|------|-------------------|------|
| device | `ttySx` for a serial port, beside `tty0`, `ttyX`, `lp0` and `ttyUSB0` | x-2 |
| options, for a serial port | `BBBBPNF`: the speed `BBBB`, the parity `P` (`n`, `o` or `e`), the number of bits `N`, and the flow control `F` (`r` for RTS) | x-3 |
| default options | `9600n8` | x-4 |
| maximum speed | 115200 | x-5 |

## Pitfalls

- **The stated maximum is not enforced.** The document says "The maximum
  baudrate is 115200." and does not say what happens to a higher speed. The
  8250 driver starts a console asked for a speed its port's clock cannot run
  at another speed, with no error (`gokrazy-build-pins.md`, "Facts"), so a
  writer refuses such a speed itself.
- **The parser accepts more than the document writes.** The parity and bits
  are read as one character each, and an unknown character becomes no parity
  or 8 bits without a word (`gokrazy-build-pins.md`, "Facts"). A writer that
  wants the value to mean what it says keeps to the document's letters.
- **Several consoles of one type.** The document's rule for repeated device
  types differs from its rule for distinct types: output appears only on the
  first device of each type, and `/dev/console` follows the registration
  order.

## Compliance Checklist

Note: serial-console.rst is kernel documentation, not an IETF RFC, and writes
no capitalised RFC 2119 keyword. Each row quotes the sentence that states a
part of the option Ze writes, at MUST, as the efivarfs summary does for its
file layout.

- [ ] [LINUX-SERIAL-CONSOLE-x-1] [MUST] The format of this option is:: console=device,options (§x) {gap: no Ze code checks a console value against this form yet; the model console rule of plan/post-release/features/spec-onie-1-hardware-model.md (AC-24) is planned to}
- [ ] [LINUX-SERIAL-CONSOLE-x-2] [MUST] ttyX for any other virtual console ttySx for a serial port (§x) {gap: no Ze code checks that a console value names a serial port yet; the model console rule of plan/post-release/features/spec-onie-1-hardware-model.md (AC-24) is planned to}
- [ ] [LINUX-SERIAL-CONSOLE-x-3] [MUST] For the serial port this defines the baudrate/parity/bits/flow control of the port, in the format BBBBPNF, where BBBB is the speed, P is parity (n/o/e), N is number of bits, and F is flow control ('r' for RTS). (§x) {gap: no Ze code checks a console value's options against this form yet; the model console rule of plan/post-release/features/spec-onie-1-hardware-model.md (AC-24) is planned to}
- [ ] [LINUX-SERIAL-CONSOLE-x-4] [MUST] and F is flow control ('r' for RTS). Default is 9600n8. (§x) {gap: no Ze code reads a console value whose options are left out as this default yet; the model console rule of plan/post-release/features/spec-onie-1-hardware-model.md (AC-24) is planned to}
- [ ] [LINUX-SERIAL-CONSOLE-x-5] [MUST] The maximum baudrate is 115200. (§x) {gap: no Ze code refuses a console speed above 115200 yet; the model console rule of plan/post-release/features/spec-onie-1-hardware-model.md (AC-24) is planned to}
- [ ] [LINUX-SERIAL-CONSOLE-x-6] [MUST] You must compile serial support into the kernel and not as a module. (§x) {gap: deploy/kernel/runtime/kernel.config and deploy/kernel/installer/kernel.config set CONFIG_SERIAL_8250=y and CONFIG_SERIAL_8250_CONSOLE=y, and no require manifest or test asserts either; the test planned by plan/post-release/features/spec-onie-1-hardware-model.md (TestShippedKernelsBuildTheSerialConsoleIn) is to}
