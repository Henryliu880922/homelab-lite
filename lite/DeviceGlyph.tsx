import { HardwareGlyph } from "../src/components/HardwareGlyph";
import { IconLaptop, IconServer } from "../src/components/v5/KubaiIcons";
import { inferDeviceKind } from "../src/engine/normalize/clientsAndPorts";
import type { DeviceKind } from "../src/types/network";
import type { Device } from "./api";

// Names people give in Traditional Chinese. The shared rules only know the Simplified ones.
const HANT: Array<[RegExp, DeviceKind]> = [
  [/電視/, "tv"],
  [/筆電|筆記型/, "laptop"],
  [/手機/, "phone"],
  [/平板/, "ipad"],
  [/攝影機|監視|鏡頭/, "camera"],
  [/喇叭|音響/, "speaker"],
  [/遊戲機/, "console"],
  [/冷氣/, "ac"],
  [/洗衣機/, "washer"],
  [/冰箱/, "refrigerator"],
  [/掃地/, "vacuum"],
  [/電風扇|風扇/, "pedestal-fan"],
  [/清淨機/, "air-purifier"],
  [/插座/, "smart-plug"],
  [/投影/, "projector"],
  [/燈/, "ceiling-light"],
];

function kindOf(d: Device): DeviceKind | undefined {
  const text = `${d.alias ?? ""} ${d.name}`;
  const named = HANT.find(([re]) => re.test(text));
  if (named) return named[1];
  if (/deco|mesh/i.test(text)) return "mesh-ap";
  if (/espressif|\besp[-_ ]?\d*/i.test(text)) return "iot";
  const kind = inferDeviceKind(d.alias ?? "", d.name, d.mac, d.ip);
  return kind === "pc-tower" ? undefined : kind; // "pc-tower" there means: no idea
}

/** The picture of a device. One nobody can identify gets a plain outline. */
export function DeviceGlyph({ device, size = 32 }: { device: Device; size?: number }) {
  const kind = device.switch ? undefined : kindOf(device);
  const Plain = device.switch ? IconServer : IconLaptop;
  return (
    <span className="glyph" style={{ width: size, height: size }} aria-hidden="true">
      {kind ? (
        <span style={{ display: "inline-flex", transform: `scale(${size / 28})` }}>
          <HardwareGlyph kind={kind} size="xs" />
        </span>
      ) : (
        <Plain size={Math.round(size * 0.62)} />
      )}
    </span>
  );
}
