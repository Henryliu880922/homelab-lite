import type { SwitchLive } from "./api";
import { rate } from "./format";

/** The sockets of a switch as it reports them itself. */
export function SwitchPorts({ name, port, uplink, live, groups }: { name: string; port: string; uplink: number; live: SwitchLive; groups: { order?: number; note: string; devices: unknown[] }[] }) {
  if (!live.ok) {
    return (
      <div className="switch-ports">
        <h2>{name}</h2>
        <p className="bad">{live.error}</p>
      </div>
    );
  }
  const what = (n: number) => {
    if (n === uplink) return `路由器 ${port.toUpperCase()}`;
    const g = groups.find((x) => x.order === n);
    return g ? `${g.note}，${g.devices.length} 台` : "—";
  };
  return (
    <div className="switch-ports">
      <h2>{name}</h2>
      <table className="plain">
        <thead>
          <tr>
            <th>孔</th>
            <th>狀態</th>
            <th>接的是</th>
            <th className="num">送出</th>
            <th className="num">收到</th>
          </tr>
        </thead>
        <tbody>
          {(live.ports ?? []).map((p) => (
            <tr key={p.n}>
              <td>{p.n}</td>
              <td className={p.up ? "" : "off"}>{p.up ? `${p.speed || "?"} Mbps` : "沒接"}</td>
              <td>{p.up ? what(p.n) : "—"}</td>
              <td className="num">{p.up ? rate(p.txBps) : "—"}</td>
              <td className="num">{p.up ? rate(p.rxBps) : "—"}</td>
            </tr>
          ))}
        </tbody>
      </table>
      {!live.source && groups.some((g) => g.order === 99) && <p className="hint">這台交換器不會回報裝置接在哪一孔。還有裝置沒設定孔位，請按上面的「編輯」選孔。</p>}
    </div>
  );
}
