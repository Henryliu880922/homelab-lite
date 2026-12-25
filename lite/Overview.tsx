import { useState } from "react";
import { DualAreaChart, SignalBars, WifiSignalRuler } from "../src/components/v5/primitives/Charts";
import { classifyWifiRssi, wifiSignalColorVar } from "../src/lib/signalTone";
import type { Page } from "./App";
import type { Device, RatePoint, State } from "./api";
import { DeviceGlyph } from "./DeviceGlyph";
import { bytes, clock, duration, labelOf, rate } from "./format";
import { RouterPicture } from "./Router";
import { t } from "./i18n";

const SERVICE_STATE = { running: "執行中", stopped: "沒有執行", loaded: "規則已載入", unloaded: "規則未載入" };

/** Even steps for the chart. A step without a sample is -1 and stays empty. */
function steps(points: RatePoint[], stepMs: number, count: number, end: number) {
  const up = Array<number>(count).fill(0);
  const down = Array<number>(count).fill(0);
  const seen = Array<number>(count).fill(0);
  for (const p of points) {
    const i = count - 1 - Math.floor((end - p.at) / stepMs);
    if (i < 0 || i >= count) continue;
    up[i] += p.up;
    down[i] += p.down;
    seen[i]++;
  }
  const mean = (sum: number[]) => sum.map((v, i) => (seen[i] ? v / seen[i] / 1e6 : -1));
  return { up: mean(up), down: mean(down), times: seen.map((_, i) => clock(end - (count - 1 - i) * stepMs)) };
}

export function Signal({ devices }: { devices: Device[] }) {
  const heard = devices.filter((d) => d.online && d.signal !== undefined);
  const weak = heard.filter((d) => classifyWifiRssi(d.signal) === "fair").length;
  const poor = heard.filter((d) => classifyWifiRssi(d.signal) === "poor").length;
  const dots = heard.map((d) => ({
    id: d.mac,
    name: labelOf(d),
    dbm: d.signal ?? 0,
    x: Math.min(100, Math.max(0, (((d.signal ?? 0) + 90) / 60) * 100)),
    col: wifiSignalColorVar(d.signal),
  }));
  return (
    <section>
      <h2>
        {t("Wi-Fi 訊號分布")}
        <small>
          {t("良好")} <b className="ok">{heard.length - weak - poor}</b> {t("偏弱")} <b className="warn">{weak}</b> {t("很弱")} <b className="bad">{poor}</b>
        </small>
      </h2>
      {heard.length === 0 ? <p className="empty">{t("目前沒有裝置連上這台路由器的 Wi-Fi。")}</p> : <WifiSignalRuler dots={dots} />}
      <p className="hint">{t("單位是 dBm，越靠右訊號越強。只包含直接連到這台路由器的裝置，看不到連在其他無線基地台或 Mesh 主機上的。")}</p>
    </section>
  );
}

export function Overview({ state, recent, day, go }: { state: State; recent: RatePoint[]; day: RatePoint[]; go: (page: Page) => void }) {
  const [line, setLine] = useState(0);
  const { system: s } = state;
  const online = state.devices.filter((d) => d.online);
  const total = (d: Device) => (d.downBps ?? 0) + (d.upBps ?? 0);
  const busiest = online.filter((d) => total(d) > 0).sort((a, b) => total(b) - total(a));
  const wan = state.wans[Math.min(line, state.wans.length - 1)];
  const sum = (key: "upBps" | "downBps") => state.wans.reduce((n, w) => n + (w[key] ?? 0), 0);
  const dayTotal = day.reduce((n, p) => ({ up: n.up + p.up, down: n.down + p.down }), { up: 0, down: 0 });
  const live = steps(recent, 10000, 90, state.at);
  const past = steps(day.map((p) => ({ at: p.at, up: (p.up * 8) / 300, down: (p.down * 8) / 300 })), 300000, 288, state.at);
  return (
    <div className="overview">
      <aside>
        <div className="router">
          <RouterPicture ports={state.ports} />
          <p>{t("已開機 {0}", duration(s.uptimeSec))}</p>
        </div>
        <div className="counts">
          <span>
            <b>
              {state.ports.filter((p) => p.up).length}/{state.ports.length}
            </b>{" "}
            {t("網路孔")}
          </span>
          <span>
            <b>{state.radios?.length ?? 0}</b> Wi-Fi
          </span>
          <span>
            <b>{online.length}</b> {t("裝置")}
          </span>
        </div>
        {state.wans.length > 1 && (
          <div className="seg" role="group" aria-label={t("外網線路")}>
            {state.wans.map((w, i) => (
              <button key={w.name} type="button" aria-pressed={i === line} onClick={() => setLine(i)}>
                <span className={`dot ${w.up ? "ok" : "bad"}`} /> {w.name}
              </button>
            ))}
          </div>
        )}
        {wan && (
          <dl>
            <dt>{t("狀態")}</dt>
            <dd className={wan.up ? "ok" : "bad"}>{wan.up ? t("已連線 {0}", duration(wan.uptimeSec)) : t("未連線")}</dd>
            <dt>IPv4</dt>
            <dd>{wan.ip || "—"}</dd>
            <dt>{t("延遲")}</dt>
            <dd>{wan.latencyMs == null ? "—" : `${wan.latencyMs.toFixed(1)} ms`}</dd>
            <dt>{t("即時網速")}</dt>
            <dd>
              <span className="up">↑ {rate(wan.upBps)}</span> <span className="down">↓ {rate(wan.downBps)}</span>
            </dd>
          </dl>
        )}
        <h2>
          {t("路由器")}
          <button type="button" className="link" onClick={() => go("hardware")}>
            {t("看硬體")}
          </button>
        </h2>
        <dl>
          <dt>{t("處理器")}</dt>
          <dd>{s.cpuPct == null ? "—" : `${s.cpuPct.toFixed(0)}%`}</dd>
          <dt>{t("記憶體")}</dt>
          <dd>
            {t("可用 {0} / {1}", bytes(s.memAvail), bytes(s.memTotal))}
          </dd>
          <dt>{t("溫度")}</dt>
          <dd>{s.tempC == null ? "—" : `${s.tempC.toFixed(0)}°C`}</dd>
          <dt>{t("連線數")}</dt>
          <dd>{s.connections}</dd>
        </dl>
        <h2>{t("服務")}</h2>
        <dl>
          {state.services.map((v) => (
            <div className="pair" key={v.name}>
              <dt>{v.name}</dt>
              <dd className={v.state === "running" || v.state === "loaded" ? "ok" : "bad"}>{t(SERVICE_STATE[v.state])}</dd>
            </div>
          ))}
        </dl>
      </aside>
      <div className="sections">
        <section>
          <h2>
            {t("即時網速")}
            <b className="up">↑ {rate(sum("upBps"))}</b>
            <b className="down">↓ {rate(sum("downBps"))}</b>
            <small className="end">{t("近 15 分鐘，所有外網合計")}</small>
          </h2>
          <DualAreaChart upSeries={live.up} downSeries={live.down} timeLabels={live.times} xLabels={[live.times[0], live.times[45], t("現在")]} height={220} stretch />
        </section>
        <section>
          <h2>{t("現在用最多網路")}</h2>
          {busiest.length === 0 ? (
            <p className="empty">{t("目前沒有裝置在傳資料。")}</p>
          ) : (
            <ul className="busiest">
              {busiest.slice(0, 6).map((d) => (
                <li key={d.mac}>
                  <DeviceGlyph device={d} size={40} />
                  <b>{labelOf(d)}</b>
                  <span className="up">↑ {rate(d.upBps)}</span>
                  <span className="down">↓ {rate(d.downBps)}</span>
                </li>
              ))}
            </ul>
          )}
        </section>
        <section>
          <h2>
            {t("24 小時流量")}
            <small>
              {t("上傳 {0}，下載 {1}", bytes(dayTotal.up), bytes(dayTotal.down))}
            </small>
            <small className="end">{t("每 5 分鐘的平均網速，重新啟動後重新累積")}</small>
          </h2>
          <DualAreaChart upSeries={past.up} downSeries={past.down} timeLabels={past.times} xLabels={[past.times[0], past.times[144], t("現在")]} height={150} stretch />
        </section>
        <Signal devices={state.devices} />
        <section>
          <h2>
            {t("裝置")}
            <small>{t("{0} 台在線", online.length)}</small>
            <button type="button" className="link" onClick={() => go("devices")}>
              {t("看全部")}
            </button>
          </h2>
          <ul className="nets">
            {state.networks.map((n) => {
              const here = online.filter((d) => d.network === n.name);
              return (
                <li key={n.name}>
                  <b>{n.name}</b>
                  <small>{n.subnet}</small>
                  <span>{t("{0} 台", here.length)}</span>
                </li>
              );
            })}
          </ul>
        </section>
      </div>
    </div>
  );
}

export function SignalText({ dbm }: { dbm?: number }) {
  if (dbm === undefined) return null;
  return (
    <span className="signal" style={{ color: wifiSignalColorVar(dbm) }}>
      <SignalBars dbm={dbm} />
      {dbm} dBm
    </span>
  );
}
