import type { Port } from "./api";
import { t } from "./i18n";

/** A drawing of the router: four antennas and one light for each socket, lit when linked. */
export function RouterPicture({ ports, width = 200 }: { ports: Port[]; width?: number }) {
  const shown = ports.slice(0, 8);
  const step = 20;
  const from = 110 - ((shown.length - 1) * step) / 2;
  return (
    <svg viewBox="0 0 220 124" width={width} role="img" aria-label={t("路由器")}>
      {[30, 76, 144, 190].map((x, i) => (
        <rect key={x} x={x - 4} y={4} width={8} height={74} rx={4} fill="#23262d" stroke="#3a3f4a" transform={`rotate(${[-7, -2, 2, 7][i]} ${x} 78)`} />
      ))}
      <path d="M22 72h176c5 0 8 2 10 6l7 22c2 7-2 12-9 12H14c-7 0-11-5-9-12l7-22c2-4 5-6 10-6Z" fill="#1b1d22" stroke="#3a3f4a" />
      <path d="M24 74h172l5 14H19Z" fill="#2a2d35" />
      {shown.map((p, i) => (
        <g key={p.name}>
          <title>{`${p.name.toUpperCase()} ${p.up ? t("已連線") : t("未連線")}`}</title>
          <rect x={from + i * step - 6} y={94} width={12} height={9} rx={1.5} fill="#0c0d10" stroke={p.name.startsWith("wan") ? "#3b8bff" : "#4a505d"} />
          <circle cx={from + i * step} cy={107} r={1.8} fill={p.up ? "#22c55e" : "#4a505d"} />
        </g>
      ))}
    </svg>
  );
}
