import { useState, type FormEvent } from "react";
import type { Device, State, Switch } from "./api";
import { labelOf } from "./format";
import { t } from "./i18n";

const SIZES = [4, 5, 6, 8, 9, 10, 12, 16, 18, 20, 24, 26, 28, 48, 52];
const BLANK: Switch = { name: "", ports: 5, networks: {}, devices: {} };

/** Where things are plugged in. The router cannot see that, so the user tells it here. */
export function SwitchForm({ state, port, onSave, onClose }: { state: State; port: string; onSave: (port: string, value: Switch | null) => Promise<void>; onClose: () => void }) {
  const old = state.switches?.[port];
  const [value, setValue] = useState<Switch>(old ?? BLANK);
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);
  const live = state.switchLive?.[port];
  const found = live?.networks ?? {};
  const learned = live?.devices ?? {};
  const behind = state.devices.filter((d) => !d.wifi && !d.switch && d.ip !== value.address && (d.port === port || value.devices[d.mac]));
  const networks = state.networks.filter((n) => behind.some((d) => d.network === n.name));

  const place = (kind: "networks" | "devices", key: string, n: number) =>
    setValue((v) => {
      const next = { ...v[kind] };
      if (n) next[key] = n;
      else delete next[key];
      return { ...v, [kind]: next };
    });
  const resize = (ports: number) =>
    setValue((v) => {
      const fit = (map: Record<string, number>) => Object.fromEntries(Object.entries(map).filter(([, n]) => n <= ports));
      return { ...v, ports, networks: fit(v.networks), devices: fit(v.devices), uplink: (v.uplink ?? 0) <= ports ? v.uplink : 0 };
    });
  const save = async (next: Switch | null) => {
    setBusy(true);
    setFailed(false);
    try {
      await onSave(port, next);
      onClose();
    } catch {
      setFailed(true);
      setBusy(false);
    }
  };
  const picker = (kind: "networks" | "devices", key: string, label: string, none: string) => (
    <select value={value[kind][key] ?? 0} onChange={(e) => place(kind, key, Number(e.target.value))} aria-label={t("{0} 接在哪一孔", label)}>
      <option value={0}>{none}</option>
      {Array.from({ length: value.ports }, (_, i) => (
        <option key={i} value={i + 1}>
          {t("第 {0} 孔", i + 1)}
        </option>
      ))}
    </select>
  );
  const follows = (d: Device) => {
    if (learned[d.mac]) return t("自動（第 {0} 孔）", learned[d.mac]);
    const n = value.networks[d.network] ?? found[d.network];
    return n ? t("跟著網段（第 {0} 孔）", n) : t("未設定");
  };
  return (
    <form
      className="switch-form"
      onSubmit={(e: FormEvent) => {
        e.preventDefault();
        void save({ ...value, name: value.name.trim() });
      }}
    >
      <h2>{t("{0} 後面的交換器", port.toUpperCase())}</h2>
      <p className="hint">{t("這裡只影響拓撲圖，不會改交換器或網路設定。有開自動讀取時，下面沒選的會自動判斷。")}</p>
      <div className="fields">
        <label>
          {t("名稱或型號")}
          <input value={value.name} maxLength={40} placeholder={t("例如 Zyxel GS1200-5 v3")} onChange={(e) => setValue((v) => ({ ...v, name: e.target.value }))} />
        </label>
        <label>
          {t("孔數")}
          <select value={value.ports} onChange={(e) => resize(Number(e.target.value))}>
            {[...new Set([...SIZES, value.ports])].sort((a, b) => a - b).map((n) => (
              <option key={n}>{n}</option>
            ))}
          </select>
        </label>
      </div>
      <h3>{t("自動讀取（SNMP）")}</h3>
      <p className="hint">{t("先在交換器的管理頁啟用 SNMP。這裡只會讀取，不需要交換器的管理密碼。位址留空就不讀取。")}</p>
      <div className="fields">
        <label>
          {t("交換器位址")}
          <input value={value.address ?? ""} maxLength={15} inputMode="decimal" autoComplete="off" onChange={(e) => setValue((v) => ({ ...v, address: e.target.value.trim() }))} />
        </label>
        <label>
          {t("讀取字串（Get Community）")}
          <input
            type="password"
            value={value.community ?? ""}
            maxLength={64}
            autoComplete="new-password"
            required={Boolean(value.address) && !old?.address}
            placeholder={old?.address ? t("已設定，不改就留空") : ""}
            onChange={(e) => setValue((v) => ({ ...v, community: e.target.value.trim() }))}
          />
        </label>
      </div>
      {live?.error && <p className="bad">{t(live.error)}</p>}
      <h3>{t("整個網段接在同一孔")}</h3>
      <ul>
        <li>
          <span>
            {t("路由器")}
            <small>{t("這條線的另一頭是 {0}", port.toUpperCase())}</small>
          </span>
          <select value={value.uplink ?? 0} onChange={(e) => setValue((v) => ({ ...v, uplink: Number(e.target.value) }))} aria-label={t("路由器接在哪一孔")}>
            <option value={0}>{live?.uplink ? t("自動（第 {0} 孔）", live.uplink) : t("未設定")}</option>
            {Array.from({ length: value.ports }, (_, i) => (
              <option key={i} value={i + 1}>
                {t("第 {0} 孔", i + 1)}
              </option>
            ))}
          </select>
        </li>
        {networks.map((n) => (
          <li key={n.name}>
            <span>
              {n.name}
              <small>{n.subnet}</small>
            </span>
            {picker("networks", n.name, n.name, found[n.name] ? t("自動（第 {0} 孔）", found[n.name]) : t("未設定"))}
          </li>
        ))}
      </ul>
      <h3>{t("個別裝置")}</h3>
      <ul>
        {behind.map((d) => (
          <li key={d.mac}>
            <span>
              {labelOf(d)}
              <small>{d.network}</small>
            </span>
            {picker("devices", d.mac, labelOf(d), follows(d))}
          </li>
        ))}
      </ul>
      {failed && <p className="bad">{t("沒有存起來，請檢查位址和讀取字串再試一次。")}</p>}
      <div className="actions">
        {old && (
          <button type="button" className="remove" disabled={busy} onClick={() => void save(null)}>
            {t("從圖上移除")}
          </button>
        )}
        <button type="button" onClick={onClose}>
          {t("取消")}
        </button>
        <button type="submit" className="primary" disabled={busy}>
          {t("儲存")}
        </button>
      </div>
    </form>
  );
}
