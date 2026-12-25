import { PortSocketSvg } from "../src/components/v5/primitives/FormPrimitives";
import type { State } from "./api";
import { bytes, rate } from "./format";
import { Signal } from "./Overview";
import { RouterPicture } from "./Router";

function Meter({ label, value, detail, pct }: { label: string; value: string; detail?: string; pct?: number }) {
  return (
    <div className="meter">
      <span>{label}</span>
      <b>{value}</b>
      <small>{detail}</small>
      {pct !== undefined && (
        <i className={pct >= 90 ? "hot" : ""}>
          <em style={{ width: `${Math.min(100, Math.max(0, pct))}%` }} />
        </i>
      )}
    </div>
  );
}

export function Hardware({ state }: { state: State }) {
  const { system: s } = state;
  return (
    <div className="sections page">
      <section className="machine">
        <RouterPicture ports={state.ports} width={240} />
        <div>
          <h2>{s.model || s.host}</h2>
          <p>{s.version}</p>
        </div>
      </section>
      <section>
        <h2>系統</h2>
        <div className="meters">
          <Meter label="處理器" value={s.cpuPct == null ? "—" : `${s.cpuPct.toFixed(0)}%`} detail={`負載 ${s.load1.toFixed(2)}`} pct={s.cpuPct ?? undefined} />
          <Meter label="記憶體" value={`可用 ${bytes(s.memAvail)}`} detail={`共 ${bytes(s.memTotal)}，本控制台用 ${bytes(s.selfMem)}`} pct={(1 - s.memAvail / Math.max(s.memTotal, 1)) * 100} />
          {s.swapTotal > 0 && <Meter label="交換空間" value={`已用 ${bytes(s.swapTotal - s.swapFree)}`} detail={`共 ${bytes(s.swapTotal)}`} pct={(1 - s.swapFree / s.swapTotal) * 100} />}
          {s.diskTotal > 0 && <Meter label="儲存空間" value={`可用 ${bytes(s.diskFree)}`} detail={`共 ${bytes(s.diskTotal)}`} pct={(1 - s.diskFree / s.diskTotal) * 100} />}
          <Meter label="溫度" value={s.tempC == null ? "—" : `${s.tempC.toFixed(0)}°C`} />
          <Meter label="連線數" value={String(s.connections)} />
        </div>
      </section>
      <section>
        <h2>網路孔</h2>
        <ul className="ports">
          {state.ports.map((p) => (
            <li key={p.name}>
              <PortSocketSvg up={p.up} speedMbps={p.speed} />
              <b>{p.name.toUpperCase()}</b>
              <small>{p.up ? (p.speed ? `${p.speed} Mbps` : "已連線") : "未連線"}</small>
              {p.up && (
                <span>
                  收 {rate(p.rxBps)}
                  <br />送 {rate(p.txBps)}
                </span>
              )}
              {p.errors > 0 && <small className="warn">接收錯誤 {p.errors}</small>}
            </li>
          ))}
        </ul>
      </section>
      {(state.radios?.length ?? 0) > 0 && (
        <section>
          <h2>Wi-Fi 網路</h2>
          <ul className="nets">
            {state.radios?.map((r) => (
              <li key={r.iface}>
                <b>{r.ssid || r.iface}</b>
                <small>
                  {r.band && `${r.band} GHz，`}頻道 {r.channel || "—"}
                  {r.mode && `，${r.mode}`}
                </small>
                <span>{r.clients} 台</span>
              </li>
            ))}
          </ul>
        </section>
      )}
      <Signal devices={state.devices} />
    </div>
  );
}
