import { PortSocketSvg } from "../src/components/v5/primitives/FormPrimitives";
import type { State } from "./api";
import { bytes, rate } from "./format";
import { Signal } from "./Overview";
import { RouterPicture } from "./Router";
import { t } from "./i18n";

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
        <h2>{t("系統")}</h2>
        <div className="meters">
          <Meter label={t("處理器")} value={s.cpuPct == null ? "—" : `${s.cpuPct.toFixed(0)}%`} detail={t("負載 {0}", s.load1.toFixed(2))} pct={s.cpuPct ?? undefined} />
          <Meter label={t("記憶體")} value={t("可用 {0}", bytes(s.memAvail))} detail={t("共 {0}，本控制台用 {1}", bytes(s.memTotal), bytes(s.selfMem))} pct={(1 - s.memAvail / Math.max(s.memTotal, 1)) * 100} />
          {s.swapTotal > 0 && <Meter label={t("交換空間")} value={t("已用 {0}", bytes(s.swapTotal - s.swapFree))} detail={t("共 {0}", bytes(s.swapTotal))} pct={(1 - s.swapFree / s.swapTotal) * 100} />}
          {s.diskTotal > 0 && <Meter label={t("儲存空間")} value={t("可用 {0}", bytes(s.diskFree))} detail={t("共 {0}", bytes(s.diskTotal))} pct={(1 - s.diskFree / s.diskTotal) * 100} />}
          <Meter label={t("溫度")} value={s.tempC == null ? "—" : `${s.tempC.toFixed(0)}°C`} />
          <Meter label={t("連線數")} value={String(s.connections)} />
        </div>
      </section>
      <section>
        <h2>{t("網路孔")}</h2>
        <ul className="ports">
          {state.ports.map((p) => (
            <li key={p.name}>
              <PortSocketSvg up={p.up} speedMbps={p.speed} />
              <b>{p.name.toUpperCase()}</b>
              <small>{p.up ? (p.speed ? `${p.speed} Mbps` : t("已連線")) : t("未連線")}</small>
              {p.up && (
                <span>
                  {t("收 {0}", rate(p.rxBps))}
                  <br />
                  {t("送 {0}", rate(p.txBps))}
                </span>
              )}
              {p.errors > 0 && <small className="warn">{t("接收錯誤 {0}", p.errors)}</small>}
            </li>
          ))}
        </ul>
      </section>
      {(state.radios?.length ?? 0) > 0 && (
        <section>
          <h2>{t("Wi-Fi 網路")}</h2>
          <ul className="nets">
            {state.radios?.map((r) => (
              <li key={r.iface}>
                <b>{r.ssid || r.iface}</b>
                <small>
                  {r.band && t("{0} GHz，", r.band)}
                  {t("頻道 {0}", r.channel || "—")}
                  {r.mode && t("，{0}", r.mode)}
                </small>
                <span>{t("{0} 台", r.clients)}</span>
              </li>
            ))}
          </ul>
        </section>
      )}
      <Signal devices={state.devices} />
    </div>
  );
}
