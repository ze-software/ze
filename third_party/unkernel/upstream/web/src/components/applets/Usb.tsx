// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// The USB applet (#tb-usb, its panel #tb-usb-panel): this browser's WebUSB
// devices on the guest's root hub (usb.ts; Settings, USB devices, is the
// same with the help text).
// - The item: the USB mark, dim with no device attached, with the count of
//   attached ones; red when a device failed to come up (an error before it
//   connected), amber when a connected one reported an error. Hidden where
//   the browser has no WebUSB (v.why), and under sm.
// - The panel: the state as the pill (Not running, No devices, N connected,
//   Error); each attached device (#tb-usb-dev-<slot>) with its label, its
//   port and what it is doing (Settings.tsx usbUse(): speed, configured or
//   in use, the interfaces the browser keeps, an error), and Disconnect
//   (#tb-usb-dev-<slot>-disconnect: unplug and forget; the panel stays);
//   with none, a line on what to connect.
// - The header's Monitor (the kernel log: usb.ts and the guest's kernel log
//   each device) and Settings (USB devices); the footer: Connect…
//   (#tb-usb-connect, the primary action), disabled until the system runs and while every port
//   has a device. It opens the browser's chooser from the click itself
//   (connectUsb()); the panel stays open, so the device shows up in it
//   (closed meanwhile, the device is attached all the same and the toast
//   says so).
import { connectUsb, disconnectUsb, useUsb, type UsbView } from "../../usb.ts";
import type { UsbPortState } from "../../sdk.ts";
import type { PopoverProps } from "../ControlCenter.tsx";
import { usbUse } from "../Settings.tsx";
import { UsbIcon } from "../icons.tsx";
import { AppletButton, AppletPanel, ICON, type AppletItemProps, type AppletTone } from "./Applet.tsx";
import { Count, DeviceList, DeviceRow, Empty, RowButton, keepFocus, type DeviceTone } from "./Devices.tsx";

const ID = "usb";

/** A device's state: failed to come up, connected with an error, in use, other. */
function portTone(p: UsbPortState): DeviceTone {
	if (p.phase !== "connected") return p.error ? "err" : "idle";
	if (p.error) return "warn";
	return "ok";
}

/** The applet's state: the pill's word and tone, and a one-line summary (the item's tooltip). */
function summary(v: UsbView): { word: string; tone: AppletTone; line: string; attached: UsbPortState[] } {
	const attached = v.ports.filter((p) => p.attached);
	const tones = attached.map(portTone);
	const n = attached.length;
	if (!v.running) return { word: "Not running", tone: "pending", line: "USB devices: once the system runs", attached };
	if (!n) return { word: "No devices", tone: "off", line: "USB devices: none connected", attached };
	const names = attached.map((p) => p.info?.label ?? "USB device").join(", ");
	if (tones.includes("err")) return { word: "Error", tone: "err", line: `USB devices: ${names}; one failed`, attached };
	return { word: `${n} connected`, tone: tones.includes("warn") ? "warn" : "ok", line: `USB devices: ${names}`, attached };
}

export function UsbItem(props: AppletItemProps) {
	const v = useUsb();
	if (v.why) return null;
	const s = summary(v);
	return (
		<AppletButton id={ID} title={s.line} wide off={!s.attached.length} tone={s.tone} {...props}>
			<UsbIcon size={ICON} />
			{s.attached.length > 0 && <Count n={s.attached.length} />}
		</AppletButton>
	);
}

export function UsbPanel(props: PopoverProps) {
	const v = useUsb();
	const s = summary(v);
	const full = v.running && s.attached.length === v.ports.length;
	const panelId = `tb-${ID}-panel`;
	return (
		<AppletPanel id={ID} title="USB devices" icon={<UsbIcon size={16} />} state={s.word} tone={s.tone} monitor="log" settings="usb" width={360} {...props}
			actions={() => (
				<button id="tb-usb-connect" type="button" data-autofocus="" className="btn btn-sm btn-primary my-1 pointer-coarse:h-9" disabled={!v.running || full}
					title={!v.running ? "Once the system runs" : full ? "Every port has a device; disconnect one first" : "Pick a USB device for the guest"}
					onClick={() => connectUsb()}>Connect…</button>
			)}>
			{v.why ? <Empty id="tb-usb-empty">USB devices are not available: {v.why}.</Empty>
				: !s.attached.length ? (
					<Empty id="tb-usb-empty">
						{v.running ? <>No USB device. Connect one (a phone for adb, a board, a debug probe, a serial adapter) and the guest sees it in <code className="font-mono text-fg">lsusb</code>.</>
							: "USB devices attach once the system runs; the ones allowed before come back by themselves."}
					</Empty>
				) : (
					<DeviceList id="tb-usb-devs" label="USB devices">
						{s.attached.map((p) => (
							<DeviceRow key={p.slot} id={`tb-usb-dev-${p.slot}`} tone={portTone(p)} label={p.info?.label ?? "USB device"} where={`port ${p.slot + 1}`} detail={usbUse(p)}>
								<RowButton id={`tb-usb-dev-${p.slot}-disconnect`} title="Unplug it from the guest and forget it"
									onClick={() => keepFocus(panelId, () => disconnectUsb(p.slot))}>Disconnect</RowButton>
							</DeviceRow>
						))}
					</DeviceList>
				)}
		</AppletPanel>
	);
}
