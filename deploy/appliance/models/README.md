# Hardware models

A hardware model states the facts of one box that the appliance builder needs:
its architecture, its serial console, how its firmware boots, and the drivers
it needs. Each model is one file in this directory, `<name>.model`.

The builder finds the files by reading this directory, so a new file is all
that a new model needs. No code, list or help text names a model.

An appliance names its model in `image.model`, which `init --model` writes. Its
builds take `arch` and `kernel-profile` from the model. No build reads another
key yet: `model list`, `model show` and `ze-host doctor` do, and the "Meaning"
column below says what each key states for the builds that will use it.

## Add a model

1. Choose a name. It holds lower-case letters, digits and hyphens, and starts
   with a letter or a digit. The name `generic` is taken: it is the name of
   having no model, and it has no file.
2. Write `<name>.model` in this directory. The next sections give the format.
3. Run these commands from the top of the Ze source tree:

   ```sh
   ./bin/ze-host appliance model list
   ./bin/ze-host appliance model show basalt-9
   ```

`model list` reads every file here. A file that breaks a rule below is reported
with the file, the key and the form the key accepts, and `model list` then exits
1. The other models stay usable. `ze-host doctor` reports the same problem as
`doctor-appliance-model`.

`basalt-9` and `quartz-2` are invented names. They are used on this page only
and have no file here.

## Example

`basalt-9.model`, a rack box with an amd64 processor:

```json
{
  "description": "Rack box with four network ports",
  "arch": "amd64",
  "kernel-profile": "hardware",
  "firmware": ["bios", "uefi"],
  "drivers": [
    {"symbol": "BLK_DEV_NVME", "kind": "boot-critical"},
    {"symbol": "IGC", "kind": "nic"}
  ],
  "onie-platforms": ["x86_64-acme_basalt9-r0"],
  "console": "ttyS0,115200",
  "bios-version": "3.21.0-9"
}
```

`quartz-2.model`, a board with an arm64 processor that starts from U-Boot:

```json
{
  "description": "Desk board that starts from U-Boot",
  "arch": "arm64",
  "firmware": ["u-boot"],
  "dtb": "quartz-2.dtb",
  "console": "ttyAMA0,115200n8"
}
```

## Keys

Only `description` and `arch` are required. Leave out a key to state nothing
about it.

| Key | Accepted form | Meaning |
|-----|---------------|---------|
| `description` | A string of 1 to 120 characters, with no control character. An invisible format character, such as a zero width space, and a line or paragraph separator count as control characters. A broken `\u` escape is refused too | The text `model list` prints beside the name |
| `arch` | `amd64` or `arm64` | The architecture of the box |
| `kernel-profile` | The name of an installer kernel profile in `deploy/kernel/installer/` | The kernel the installer boots on this box. When it is left out, the profile is `qemu` |
| `firmware` | A list of `bios`, `uefi` and `u-boot`. `u-boot` needs `arch` `arm64` | The ways the box's firmware can start a boot program. `bios` is legacy BIOS |
| `dtb` | A file name that ends in `.dtb`, 5 to 128 characters: letters, digits, dot, underscore and hyphen, and no path. It needs `u-boot` in `firmware` | The Device Tree file that Ze's boot media give to a U-Boot board |
| `drivers` | A list of objects, each with `symbol` and `kind` and nothing else | The drivers the box needs. See "Drivers" |
| `onie-platforms` | A list of strings, each `x86_64-<machine>-r<revision>`. It needs `arch` `amd64` | The `onie_platform` strings of the switches this model describes. See "ONIE platform strings" |
| `console` | A serial port, a comma, then a speed. See "Console" | The serial console of the box |
| `bios-version` | A string of 1 to 64 characters: letters, digits, dot, underscore and hyphen | The BIOS version of the unit the facts were read from. See "BIOS version" |
| `vpp-platform` | A string of 1 to 32 characters: lower-case letters, digits and hyphens, starting with a letter or a digit | The variant of Ze's VPP bundle this box needs. When it is left out, the box takes the generic bundle of its architecture. It never leaves VPP out of the image |

These rules apply to the whole file:

- The file is a regular file, not a symbolic link, and holds at most 16384
  bytes.
- It is UTF-8 text that holds one JSON object, with nothing but white space
  after it.
- A key is written exactly as the table spells it. An unknown key, a key in
  another letter case, and a key stated twice are refused.
- `null`, also inside a list, and an empty list are refused. To state nothing,
  leave the key out.
- A list holds no value twice.

A file whose name does not end in `.model`, such as this page, is ignored.

Ze cannot see the box, so some mistakes pass these rules. When `dtb` is left
out, you state that the U-Boot board needs no Device Tree file from Ze. A
`vpp-platform` can name a variant that nobody has built.

## Drivers

`symbol` is the driver's name in the kernel configuration, without `CONFIG_`:
upper-case letters, digits and underscores, such as `BLK_DEV_NVME`. State a
symbol once in the list, whatever its `kind`.

| `kind` | Use it for | In the kernel |
|--------|------------|---------------|
| `boot-critical` | A driver the box cannot boot without, such as its disk controller's | Built in (`=y`) |
| `nic` | The driver of a network port | A module (`=m`) |

`model show` and `ze-host doctor` compare each driver with the kernel
configuration fragments in `deploy/kernel/runtime/`. They warn when the
fragments do not request the driver in the form of the last column, and name the
line to write and its file. They do not read a built kernel, so a driver with no
warning is requested, not proven.

## ONIE platform strings

ONIE joins three parts into the string: the architecture, the machine name and
the revision. The architecture is `x86_64`. The machine name starts with a
letter or a digit and holds letters, digits, underscores and hyphens. The
revision is a decimal number after `-r`. Read the string on the switch, from
`onie_platform` in `/etc/machine.conf`.

## Console

The value is written as Linux writes it after `console=`: a serial port, one
comma, then the speed and, when you need them, the parity and the bits.
`ttyS0,115200` and `ttyS0,115200n8` mean the same.

| Part | Accepted |
|------|----------|
| Port | `ttyS0` to `ttyS7`. On an `arm64` model, also `ttyAMA0` to `ttyAMA13`, the ports of the ARM PL011 driver |
| Speed | `9600`, `19200`, `38400`, `57600` or `115200` |
| Parity and bits | Nothing, which means `n8`, or one of `n8`, `n7`, `e8`, `e7`, `o8` and `o7` |

Every other form is refused. Linux reads many of them as another setting or
another port and reports no error; the rest Ze does not support. When `console`
is left out, the box keeps the consoles of an appliance that has no model.

Read the port and the speed from a running unit (`cat /proc/cmdline`). Ze cannot
check either one against the box:

- A `ttyAMA` port that the box does not have gives no serial console.
- A `ttyS` port that cannot run the stated speed starts at another speed, with
  no error.

### A port that keeps the speed of its firmware

Some PL011 ports ignore the speed in the console value. In the Linux driver
these are the ports with `fixed_options`: the UART of Arm's Server Base System
Architecture (SBSA), and the one named QDF2400 E44. Such a port runs at the
speed its firmware set, with 8 bits and no parity. Only the port name in the
console value has an effect.

For such a port:

- State the speed the firmware set. Add no parity and bits, or `n8`.
- When that speed is not in the table above, state `115200` and write the real
  speed in `description`. The port still runs at the speed of its firmware, and
  whoever connects to the box reads the speed to use.
- Do not leave `console` out. The image would then name `ttyS0`.

## BIOS version

`bios-version` is optional. It records which firmware the unit had when its
facts were read, so that a reader can compare it with another unit.
`model show` prints it. Ze never matches a device against it.
