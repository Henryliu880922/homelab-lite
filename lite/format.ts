export function rate(bps: number | null | undefined): string {
  if (bps == null) return "—";
  if (bps >= 1e9) return `${(bps / 1e9).toFixed(2)} Gbps`;
  if (bps >= 1e6) return `${(bps / 1e6).toFixed(bps >= 1e8 ? 0 : 1)} Mbps`;
  if (bps >= 1e3) return `${Math.round(bps / 1e3)} Kbps`;
  return bps > 0 ? "<1 Kbps" : "0 Kbps";
}

export function bytes(n: number): string {
  for (const [unit, size] of [["TB", 2 ** 40], ["GB", 2 ** 30], ["MB", 2 ** 20]] as const) {
    if (n >= size) return `${(n / size).toFixed(n / size >= 100 ? 0 : 1)} ${unit}`;
  }
  return `${Math.round(n / 1024)} KB`;
}

export function duration(sec: number): string {
  const d = Math.floor(sec / 86400);
  const h = Math.floor((sec % 86400) / 3600);
  const m = Math.floor((sec % 3600) / 60);
  if (d > 0) return `${d} 天 ${h} 小時`;
  return h > 0 ? `${h} 小時 ${m} 分` : `${m} 分`;
}

export function clock(at: number): string {
  return new Date(at).toLocaleTimeString("zh-TW", { hour: "2-digit", minute: "2-digit", hour12: false });
}

export const ipKey = (ip: string): number => ip.split(".").reduce((n, part) => n * 256 + (Number(part) || 0), 0);

type Named = { alias?: string; name: string; ip: string; mac: string; vendor?: string; privateMac?: boolean };

export const hasName = (d: Named): boolean => Boolean(d.alias || d.name);

/** The name of a device. Without one: the maker and the last part of the address. */
export const labelOf = (d: Named): string => {
  if (hasName(d)) return d.alias || d.name;
  const kind = d.vendor || (d.privateMac ? "私人位址裝置" : "");
  if (!kind) return d.ip || d.mac;
  return `${kind} ${d.ip ? `.${d.ip.split(".").pop()}` : d.mac.slice(-5)}`;
};
