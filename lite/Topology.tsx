import { useMemo, useState } from "react";
import { IconGlobe, IconNetwork, IconServer, IconWifi } from "../src/components/v5/KubaiIcons";
import { useCompactLayout } from "../src/hooks/useCompactLayout";
import type { Device, State, Switch } from "./api";
import { DeviceGlyph } from "./DeviceGlyph";
import { labelOf, rate } from "./format";
import { RouterPicture } from "./Router";
import { SwitchForm } from "./SwitchForm";
import { SwitchPorts } from "./SwitchPorts";
import { currentLang, t } from "./i18n";

interface Group {
  id: string;
  title: string;
  note: string;
  wifi: boolean;
  behind?: string; // router socket of the switch this group hangs on
  order?: number;
  devices: Device[];
}

const load = (list: Device[]) => list.reduce((n, d) => ({ up: n.up + (d.upBps ?? 0), down: n.down + (d.downBps ?? 0) }), { up: 0, down: 0 });
const Rates = ({ up, down }: { up: number | null; down: number | null }) => (
  <small>
    <span className="up">↑ {rate(up)}</span> <span className="down">↓ {rate(down)}</span>
  </small>
);

function groupsOf(state: State, by: "network" | "port"): Group[] {
  // A switch is drawn as a node of its own.
  const drawn = new Set(Object.values(state.switches ?? {}).map((sw) => sw.address));
  const online = state.devices.filter((d) => d.online && !(by === "port" && d.switch && drawn.has(d.ip)));
  if (by === "network") {
    return state.networks
      .map((n) => ({ id: n.name, title: n.name, note: n.subnet, wifi: false, devices: online.filter((d) => d.network === n.name) }))
      .filter((g) => g.devices.length > 0);
  }
  const groups = new Map<string, Group>();
  for (const d of online) {
    const socket = d.wifi || d.port || "";
    const sw = d.wifi ? undefined : state.switches?.[socket];
    const live = state.switchLive?.[socket];
    // What was entered by hand wins over what the switch reports.
    const place = sw ? (sw.devices[d.mac] ?? live?.devices?.[d.mac] ?? sw.networks[d.network] ?? live?.networks?.[d.network] ?? 0) : 0;
    const id = sw ? `${socket}/${place}` : socket;
    let g = groups.get(id);
    if (!g && sw) {
      g = { id, title: place ? t("第 {0} 孔", place) : t("未設定孔位"), note: "", wifi: false, behind: socket, order: place || 99, devices: [] };
      groups.set(id, g);
    }
    if (!g) {
      const radio = state.radios?.find((r) => r.iface === id);
      const port = state.ports.find((p) => p.name === id);
      g = {
        id,
        title: radio ? radio.ssid || id : id ? id.toUpperCase() : t("位置不明"),
        note: radio ? `Wi-Fi ${radio.band && `${radio.band} GHz`}` : port?.speed ? t("有線 {0} Mbps", port.speed) : "",
        wifi: Boolean(d.wifi),
        devices: [],
      };
      groups.set(id, g);
    }
    g.devices.push(d);
  }
  for (const g of groups.values()) if (g.behind) g.note = [...new Set(g.devices.map((d) => d.network).filter(Boolean))].join(t("、"));
  const rank = (g: Group) => `${g.wifi ? 1 : 0}${g.behind ?? g.id}`;
  return [...groups.values()].sort((a, b) => rank(a).localeCompare(rank(b)) || (a.order ?? 0) - (b.order ?? 0));
}

const ROW = 56;
const PLAIN = { wan: 0, router: 210, switch: 0, group: 480, device: 760, width: 1000 };
const DEEP = { wan: 0, router: 180, switch: 400, group: 620, device: 860, width: 1100 };

/** Line from (x1,y1) to (x2,y2). It gets thicker with traffic, and only a line in use moves. */
function Link({ from, to, bps }: { from: [number, number]; to: [number, number]; bps: number }) {
  const mid = (from[0] + to[0]) / 2;
  const d = `M${from[0]} ${from[1]}C${mid} ${from[1]} ${mid} ${to[1]} ${to[0]} ${to[1]}`;
  const width = bps > 0 ? Math.min(12, 3 + Math.max(0, Math.log10(bps / 1e4)) * 2.2) : 2;
  return (
    <>
      <path d={d} className="link-base" strokeWidth={width} />
      {bps > 1e4 && <path d={d} className="link-flow" strokeWidth={Math.max(1.5, width / 3)} />}
    </>
  );
}

export function Topology({ state, onSwitch }: { state: State; onSwitch: (port: string, value: Switch | null) => Promise<void> }) {
  const switches = state.switches ?? {};
  const known = Object.keys(switches);
  const [picked, setBy] = useState<"network" | "port" | null>(null);
  const by = picked ?? (known.length > 0 ? "port" : "network");
  const [editing, setEditing] = useState<string | null>(null);
  const [closed, setClosed] = useState<ReadonlySet<string>>(new Set());
  const compact = useCompactLayout();
  const lang = currentLang();
  // The titles are texts, so they are made again in the other language.
  const groups = useMemo(() => groupsOf(state, by), [state, by, lang]);
  const toggle = (id: string) =>
    setClosed((old) => {
      const next = new Set(old);
      if (!next.delete(id)) next.add(id);
      return next;
    });

  let row = 0;
  const placed = groups.map((g) => {
    const open = !closed.has(`${by}/${g.id}`);
    const first = row;
    row += Math.max(1, open ? g.devices.length : 1) + 0.35;
    return { ...g, open, first, y: ((first + row - 0.35) / 2) * ROW };
  });
  const shown = by === "port" ? known.filter((port) => placed.some((g) => g.behind === port)) : [];
  const X = shown.length > 0 ? DEEP : PLAIN;
  const W = X.width;
  const hubs = shown.map((port) => {
    const mine = placed.filter((g) => g.behind === port);
    const l = load(mine.flatMap((g) => g.devices));
    return { port, sw: switches[port], y: mine.reduce((n, g) => n + g.y, 0) / mine.length, bps: l.up + l.down, count: mine.reduce((n, g) => n + g.devices.length, 0) };
  });
  // Sockets with several wired devices behind them: something must be sharing the cable.
  const wired = state.ports
    .filter((p) => p.up && !p.name.startsWith("wan"))
    .map((p) => ({ port: p.name, count: state.devices.filter((d) => d.online && !d.wifi && d.port === p.name).length }))
    .filter((p) => switches[p.port] || p.count > 1);
  const H = Math.max(row * ROW, state.wans.length * 110, 260);
  const middle = H / 2;
  const wanY = (i: number) => middle + (i - (state.wans.length - 1) / 2) * 110;
  const top = (y: number) => ({ top: `${y}px` });

  return (
    <div className="sections page">
      <section>
        <div className="bar">
          <div className="seg" role="group" aria-label={t("分組方式")}>
            <button type="button" aria-pressed={by === "network"} onClick={() => setBy("network")}>
              {t("按網段")}
            </button>
            <button type="button" aria-pressed={by === "port"} onClick={() => setBy("port")}>
              {t("按網路孔和 Wi-Fi")}
            </button>
          </div>
          {wired.map((p) => (
            <button key={p.port} type="button" onClick={() => setEditing(p.port)}>
              {switches[p.port] ? t("編輯 {0} 的交換器", p.port.toUpperCase()) : t("在 {0} 加入交換器", p.port.toUpperCase())}
            </button>
          ))}
          <span className="hint">
            {t("線越粗，流量越大")}
          </span>
        </div>
        {editing && (
          <SwitchForm
            key={editing}
            state={state}
            port={editing}
            onSave={async (port, value) => {
              await onSwitch(port, value);
              setBy(null);
            }}
            onClose={() => setEditing(null)}
          />
        )}
        {compact ? (
          <div className="tree">
            {state.wans.map((w) => (
              <div key={w.name} className="tree-row">
                <span className={w.up ? "badge" : "badge off"}>
                  <IconGlobe size={18} />
                </span>
                <b>{w.name}</b>
                {w.up ? <Rates up={w.upBps} down={w.downBps} /> : <small className="bad">{t("未連線")}</small>}
              </div>
            ))}
            <div className="tree-router">
              <RouterPicture ports={state.ports} width={150} />
              <b>{state.system.model || state.system.host}</b>
            </div>
            {placed.map((g) => (
              <div key={g.id} className="tree-group">
                <button type="button" aria-expanded={g.open} onClick={() => toggle(`${by}/${g.id}`)}>
                  <b>{g.behind ? `${switches[g.behind].name || t("交換器")} ${g.title}` : g.title}</b>
                  <small>{g.note}</small>
                  <em>{t("{0} 台", g.devices.length)}</em>
                </button>
                {g.open &&
                  g.devices.map((d) => (
                    <div key={d.mac} className="tree-row">
                      <DeviceGlyph device={d} size={28} />
                      <b>{labelOf(d)}</b>
                      <Rates up={d.upBps} down={d.downBps} />
                    </div>
                  ))}
              </div>
            ))}
          </div>
        ) : (
        <div className="topo-scroll">
          <div className="topo" style={{ height: H, width: W }}>
            <svg width={W} height={H} aria-hidden="true">
              {state.wans.map((w, i) => (
                <Link key={w.name} from={[X.wan + 130, wanY(i)]} to={[X.router + 10, middle]} bps={(w.upBps ?? 0) + (w.downBps ?? 0)} />
              ))}
              {hubs.map((h) => (
                <Link key={h.port} from={[X.router + 150, middle]} to={[X.switch, h.y]} bps={h.bps} />
              ))}
              {placed.map((g) => {
                const l = load(g.devices);
                return (
                  <g key={g.id}>
                    <Link from={g.behind ? [X.switch + 160, hubs.find((h) => h.port === g.behind)?.y ?? middle] : [X.router + 150, middle]} to={[X.group, g.y]} bps={l.up + l.down} />
                    {g.open &&
                      g.devices.map((d, i) => <Link key={d.mac} from={[X.group + 170, g.y]} to={[X.device, (g.first + i + 0.5) * ROW]} bps={(d.upBps ?? 0) + (d.downBps ?? 0)} />)}
                  </g>
                );
              })}
            </svg>
            {state.wans.map((w, i) => (
              <div key={w.name} className="node wan" style={{ left: X.wan, ...top(wanY(i)) }}>
                <span className={w.up ? "badge" : "badge off"}>
                  <IconGlobe size={20} />
                </span>
                <b>{w.name}</b>
                {w.up ? <Rates up={w.upBps} down={w.downBps} /> : <small className="bad">{t("未連線")}</small>}
              </div>
            ))}
            <div className="node center" style={{ left: X.router, ...top(middle) }}>
              <RouterPicture ports={state.ports} width={130} />
              <b>{state.system.model || state.system.host}</b>
            </div>
            {hubs.map((h) => (
              <button key={h.port} type="button" className="node group hub" style={{ left: X.switch, ...top(h.y) }} title={t("編輯交換器")} onClick={() => setEditing(h.port)}>
                <span className="badge">
                  <IconServer size={16} />
                </span>
                <span>
                  <b>{h.sw.name || t("交換器")}</b>
                  <small>
                    {t("{0}，{1} 孔", h.port.toUpperCase(), h.sw.ports)}
                  </small>
                </span>
              </button>
            ))}
            {placed.map((g) => (
              <button key={g.id} type="button" className="node group" style={{ left: X.group, ...top(g.y) }} aria-expanded={g.open} onClick={() => toggle(`${by}/${g.id}`)}>
                <span className="badge">{g.wifi ? <IconWifi size={16} /> : <IconNetwork size={16} />}</span>
                <span>
                  <b>{g.title}</b>
                  <small>{g.note}</small>
                </span>
                <em>{g.devices.length}</em>
              </button>
            ))}
            {placed.map(
              (g) =>
                g.open &&
                g.devices.map((d, i) => (
                  <div key={d.mac} className="node device" style={{ left: X.device, ...top((g.first + i + 0.5) * ROW) }}>
                    <DeviceGlyph device={d} size={32} />
                    <span>
                      <b>{labelOf(d)}</b>
                      <Rates up={d.upBps} down={d.downBps} />
                    </span>
                  </div>
                )),
            )}
          </div>
        </div>
        )}
        {known.map((port) => {
          const live = state.switchLive?.[port];
          return live && <SwitchPorts key={port} name={switches[port].name || t("交換器")} port={port} uplink={switches[port].uplink || live.uplink} live={live} groups={groups.filter((g) => g.behind === port)} />;
        })}
        <p className="hint">{t("點一下分組可以收合。連在其他無線基地台或 Mesh 主機上的裝置也會列出來，但看不出它連的是哪一台。")}</p>
      </section>
    </div>
  );
}
