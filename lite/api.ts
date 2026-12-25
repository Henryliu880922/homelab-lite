export interface Wan {
  name: string;
  device: string;
  up: boolean;
  ip: string;
  uptimeSec: number;
  latencyMs: number | null;
  upBps: number | null;
  downBps: number | null;
}
export interface Port {
  name: string;
  up: boolean;
  speed: number;
  rxBps: number | null;
  txBps: number | null;
  rxBytes: number;
  txBytes: number;
  errors: number;
}
export interface Device {
  mac: string;
  ip: string;
  name: string;
  alias?: string;
  /** Maker of the network card. */
  vendor?: string;
  /** The device made its address up, so the maker is not known. */
  privateMac?: boolean;
  /** One of the switches drawn on the topology page. */
  switch?: boolean;
  network: string;
  online: boolean;
  static: boolean;
  wifi?: string;
  signal?: number;
  port?: string;
  conns: number;
  upBps: number | null;
  downBps: number | null;
}
export interface Radio {
  iface: string;
  ssid: string;
  band: "2.4" | "5" | "6" | "";
  channel: number;
  mode: string;
  clients: number;
}
/** What the user says about a switch behind a socket of the router. */
export interface Switch {
  name: string;
  ports: number;
  networks: Record<string, number>;
  devices: Record<string, number>;
  /** Socket the router is on, 0 if not told. */
  uplink?: number;
  /** Set when the console asks the switch itself, over SNMP. */
  address?: string;
  /** Only ever sent, the router does not give it back. */
  community?: string;
}
/** What the switch itself reports. */
export interface SwitchLive {
  ok: boolean;
  error?: string;
  ports: { n: number; up: boolean; speed: number; rxBps: number | null; txBps: number | null }[] | null;
  uplink: number;
  networks: Record<string, number> | null;
  devices: Record<string, number> | null;
  source?: "mac" | "vlan";
}
export interface State {
  at: number;
  system: {
    host: string;
    model: string;
    version: string;
    uptimeSec: number;
    cpuPct: number | null;
    load1: number;
    memTotal: number;
    memAvail: number;
    swapTotal: number;
    swapFree: number;
    diskTotal: number;
    diskFree: number;
    tempC: number | null;
    connections: number;
    selfMem: number;
  };
  wans: Wan[];
  ports: Port[];
  networks: { name: string; device: string; subnet: string }[];
  radios: Radio[] | null;
  devices: Device[];
  services: { name: string; state: "running" | "stopped" | "loaded" | "unloaded" }[];
  notes: string[];
  switches: Record<string, Switch> | null;
  switchLive: Record<string, SwitchLive> | null;
}
export interface RatePoint {
  at: number;
  up: number;
  down: number;
}
export interface History {
  recent: RatePoint[];
  day: RatePoint[];
  bucketSec: number;
}

export class ApiError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

export async function call<T>(path: string, body?: unknown, signal?: AbortSignal): Promise<T> {
  const res = await fetch(`/api/v1/${path}`, {
    method: body === undefined ? "GET" : "POST",
    headers: body === undefined ? undefined : { "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
    cache: "no-store",
    credentials: "same-origin",
    signal,
  });
  if (!res.ok) {
    const info = (await res.json().catch(() => ({}))) as { error?: string };
    throw new ApiError(res.status, info.error ?? `HTTP ${res.status}`);
  }
  return (await res.json()) as T;
}
