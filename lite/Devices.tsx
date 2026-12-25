import { useMemo, useState, type FormEvent } from "react";
import type { Device, State } from "./api";
import type { Trends } from "./App";
import { DeviceGlyph } from "./DeviceGlyph";
import { hasName, ipKey, labelOf as label, rate } from "./format";
import { SignalText } from "./Overview";
import { currentLang, t } from "./i18n";

type Sort = "down" | "up" | "name" | "ip";
type Link = "" | "wired" | "wifi";

/** Upload above, download below, each device on its own scale. */
function Trend({ up, down }: { up: number[]; down: number[] }) {
  const top = Math.max(1, ...up, ...down);
  const bars = (list: number[], sign: number) =>
    list.map((v, i) => (v > 0 ? `M${(24 - list.length + i) * 3 + 1.5} ${11 + sign}v${sign * Math.max(1, Math.sqrt(v / top) * 9)}` : "")).join("");
  return (
    <svg className="trend" width={72} height={22} aria-hidden="true">
      <path d={bars(up, -1)} stroke="var(--rate-up)" strokeWidth={2} />
      <path d={bars(down, 1)} stroke="var(--rate-down)" strokeWidth={2} />
    </svg>
  );
}

function Name({ device, onRename }: { device: Device; onRename: (mac: string, name: string) => Promise<void> }) {
  const [draft, setDraft] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);
  if (draft === null) {
    return (
      <div className="name">
        <DeviceGlyph device={device} size={34} />
        <span>
          <b>
            {label(device)} <i className={`dot ${device.online ? "ok" : ""}`} title={device.online ? t("在線") : t("離線")} />
          </b>
          {device.alias && device.name && <small>{device.name}</small>}
          {!hasName(device) && <small>{t("沒有提供名稱")}</small>}
        </span>
        <button type="button" className="link" onClick={() => setDraft(device.alias ?? "")} aria-label={t("替 {0} 改名", label(device))}>
          {t("改名")}
        </button>
      </div>
    );
  }
  const save = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setFailed(false);
    try {
      await onRename(device.mac, draft.trim());
      setDraft(null);
    } catch {
      setFailed(true);
    } finally {
      setBusy(false);
    }
  };
  return (
    <form className="name" onSubmit={save}>
      <input value={draft} maxLength={40} onChange={(e) => setDraft(e.target.value)} placeholder={device.name || device.ip} aria-label={t("裝置名稱")} autoFocus />
      <button type="button" className="quiet" onClick={() => setDraft(null)}>
        {t("取消")}
      </button>
      <button type="submit" className="primary" disabled={busy}>
        {failed ? t("沒存成功，再試一次") : t("儲存")}
      </button>
    </form>
  );
}

const radioName = (state: State, iface: string): string => {
  const r = state.radios?.find((x) => x.iface === iface);
  return r ? `${r.ssid || "Wi-Fi"}${r.band ? ` ${r.band}G` : ""}` : "Wi-Fi";
};

export function Devices({ state, trends, onRename }: { state: State; trends: Trends; onRename: (mac: string, name: string) => Promise<void> }) {
  const [query, setQuery] = useState("");
  const [link, setLink] = useState<Link>("");
  const [network, setNetwork] = useState("");
  const [sort, setSort] = useState<Sort>("down");
  const [offline, setOffline] = useState(false);
  const list = useMemo(() => {
    const q = query.trim().toLowerCase();
    const by: Record<Sort, (a: Device, b: Device) => number> = {
      down: (a, b) => (b.downBps ?? -1) - (a.downBps ?? -1),
      up: (a, b) => (b.upBps ?? -1) - (a.upBps ?? -1),
      name: (a, b) => label(a).localeCompare(label(b), currentLang() === "en" ? "en" : "zh-Hant"),
      ip: () => 0,
    };
    return state.devices
      .filter((d) => (offline || d.online) && (!network || d.network === network))
      .filter((d) => !link || (link === "wifi") === Boolean(d.wifi))
      .filter((d) => !q || [label(d), d.name, d.vendor, d.ip, d.mac].some((v) => v?.toLowerCase().includes(q)))
      .sort((a, b) => Number(b.online) - Number(a.online) || by[sort](a, b) || ipKey(a.ip) - ipKey(b.ip));
  }, [state.devices, query, link, network, sort, offline]);
  const online = state.devices.filter((d) => d.online);
  const wireless = online.filter((d) => d.wifi).length;
  return (
    <div className="sections page">
      <div className="filters">
        <div className="seg" role="group" aria-label={t("連線方式")}>
          {([["", t("全部 {0}", online.length)], ["wifi", t("本機 Wi-Fi {0}", wireless)], ["wired", t("其他 {0}", online.length - wireless)]] as const).map(([id, text]) => (
            <button key={id} type="button" aria-pressed={link === id} onClick={() => setLink(id)}>
              {text}
            </button>
          ))}
        </div>
        <input type="search" value={query} onChange={(e) => setQuery(e.target.value)} placeholder={t("搜尋名稱、IP 或 MAC")} aria-label={t("搜尋裝置")} />
        <select value={network} onChange={(e) => setNetwork(e.target.value)} aria-label={t("網段")}>
          <option value="">{t("所有網段")}</option>
          {state.networks.map((n) => (
            <option key={n.name}>{n.name}</option>
          ))}
        </select>
        <select value={sort} onChange={(e) => setSort(e.target.value as Sort)} aria-label={t("排序")}>
          <option value="down">{t("下載網速")}</option>
          <option value="up">{t("上傳網速")}</option>
          <option value="name">{t("名稱")}</option>
          <option value="ip">IP</option>
        </select>
        <label>
          <input type="checkbox" checked={offline} onChange={(e) => setOffline(e.target.checked)} /> {t("顯示離線")}
        </label>
      </div>
      <section>
        {list.length === 0 ? (
          <p className="empty">{t("沒有符合的裝置。")}</p>
        ) : (
          <table>
            <thead>
              <tr>
                <th>{t("裝置")}</th>
                <th>{t("位址")}</th>
                <th>{t("接入")}</th>
                <th>{t("訊號")}</th>
                <th className="num">{t("即時網速")}</th>
                <th className="num">{t("連線")}</th>
              </tr>
            </thead>
            <tbody>
              {list.map((d) => (
                <tr key={d.mac} className={d.online ? "" : "off"}>
                  <td>
                    <Name device={d} onRename={onRename} />
                  </td>
                  <td>
                    {d.ip || "—"}
                    {d.static && <small>{t("固定")}</small>}
                    <small className="mac">{d.mac}</small>
                  </td>
                  <td>
                    {d.network || "—"}
                    <small>{d.wifi ? radioName(state, d.wifi) : d.port ? t("有線 {0}", d.port.toUpperCase()) : ""}</small>
                  </td>
                  <td>
                    <SignalText dbm={d.signal} />
                  </td>
                  <td className="num">
                    <span className="rates">
                      <Trend {...(trends.get(d.mac) ?? { up: [], down: [] })} />
                      <span>
                        <span className="up">↑ {rate(d.upBps)}</span>
                        <span className="down">↓ {rate(d.downBps)}</span>
                      </span>
                    </span>
                  </td>
                  <td className="num" data-label={t("連線")}>
                    {d.conns}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>
      <p className="hint">{t("網速只計算裝置和網際網路之間的流量。同一個網段或跨網段互傳不列入。圖示是依裝置名稱推測的，改名後會跟著變。沒有名稱的裝置會顯示網路卡品牌和 IP 的最後一段；「私人位址裝置」用的是自己產生的 MAC，看不出品牌。")}</p>
    </div>
  );
}
