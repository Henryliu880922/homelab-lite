import { useCallback, useEffect, useRef, useState, type FormEvent } from "react";
import { HomeLabBrandH } from "../src/components/v5/primitives/FormPrimitives";
import { IconCpu, IconHome, IconLaptop, IconSpeed, IconTopology } from "../src/components/v5/KubaiIcons";
import { useTheme } from "../src/hooks/useTheme";
import { ApiError, call, type History, type RatePoint, type State, type Switch } from "./api";
import { Devices } from "./Devices";
import { Hardware } from "./Hardware";
import { Overview } from "./Overview";
import { Speed } from "./Speed";
import { Topology } from "./Topology";
import { applyLang, currentLang, t, type Lang } from "./i18n";

const POLL_MS = 3000;
const HISTORY_MS = 60000;
const KEEP_MS = 15 * 60000;
const TREND = 24;

export type Trends = Map<string, { up: number[]; down: number[] }>;

const PAGES = [
  { id: "overview", label: "概覽", icon: IconHome },
  { id: "topology", label: "拓撲", icon: IconTopology },
  { id: "devices", label: "裝置", icon: IconLaptop },
  { id: "hardware", label: "硬體", icon: IconCpu },
  { id: "speed", label: "測速", icon: IconSpeed },
] as const;
export type Page = (typeof PAGES)[number]["id"];

const pageFromHash = (): Page => PAGES.find((p) => `#${p.id}` === location.hash)?.id ?? "overview";

/** Shows the language it switches to, in that language. */
function LangButton({ onLang }: { onLang: (next: Lang) => void }) {
  const next = currentLang() === "en" ? "zh" : "en";
  const name = next === "en" ? "English" : "中文";
  return (
    <button type="button" className="link" lang={next === "en" ? "en" : "zh-Hant-TW"} onClick={() => onLang(next)}>
      {name}
    </button>
  );
}

function Login({ onDone, onLang }: { onDone: () => void; onLang: (next: Lang) => void }) {
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (busy || !password) return;
    setBusy(true);
    setError("");
    try {
      await call("auth/login", { password });
      onDone();
    } catch (err) {
      const status = err instanceof ApiError ? err.status : 0;
      setPassword("");
      setError(
        status === 401 ? "密碼不對" : status === 429 ? "試太多次了，請稍後再試" : status === 503 ? "控制台還沒有密碼，請在路由器的 homelab-lite 資料夾執行 sh install.sh password" : "連不上路由器",
      );
    } finally {
      setBusy(false);
    }
  };
  return (
    <main className="login">
      <HomeLabBrandH size={52} />
      <h1>{t("HomeLab 精簡版")}</h1>
      <form onSubmit={submit}>
        <input type="password" value={password} onChange={(e) => setPassword(e.target.value)} placeholder={t("控制台密碼")} aria-label={t("控制台密碼")} autoComplete="current-password" autoFocus />
        <button type="submit" className="primary" disabled={busy || !password}>
          {busy ? t("登入中") : t("登入")}
        </button>
      </form>
      <p role="alert">{t(error)}</p>
      <LangButton onLang={onLang} />
    </main>
  );
}

export function App() {
  const { dark, toggleTheme } = useTheme();
  const [, setLang] = useState(currentLang);
  const switchLang = (next: Lang) => {
    applyLang(next);
    setLang(next);
  };
  const [auth, setAuth] = useState<"checking" | "locked" | "open">("checking");
  const [page, setPage] = useState<Page>(pageFromHash);
  const [state, setState] = useState<State | null>(null);
  const [offline, setOffline] = useState(false);
  const [recent, setRecent] = useState<RatePoint[]>([]);
  const [day, setDay] = useState<RatePoint[]>([]);
  const trends = useRef<Trends>(new Map());

  useEffect(() => {
    const onHash = () => setPage(pageFromHash());
    window.addEventListener("hashchange", onHash);
    return () => window.removeEventListener("hashchange", onHash);
  }, []);

  useEffect(() => {
    if (auth !== "checking") return;
    let alive = true;
    let timer: number | undefined;
    call<{ authenticated: boolean }>("auth/status")
      .then((r) => alive && setAuth(r.authenticated ? "open" : "locked"))
      .catch(() => {
        if (!alive) return;
        setOffline(true);
        timer = window.setTimeout(() => setAuth("locked"), POLL_MS);
      });
    return () => {
      alive = false;
      window.clearTimeout(timer);
    };
  }, [auth]);

  // Hidden pages do not ask, so the router rests.
  useEffect(() => {
    if (auth !== "open") return;
    let timer: number | undefined;
    let ctl = new AbortController();
    let historyAt = 0;
    const tick = async () => {
      window.clearTimeout(timer);
      if (document.hidden) return;
      ctl.abort();
      ctl = new AbortController();
      const { signal } = ctl;
      try {
        const next = await call<State>("lite/state", undefined, signal);
        for (const d of next.devices) {
          if (d.upBps == null || d.downBps == null) continue;
          const t = trends.current.get(d.mac) ?? { up: [], down: [] };
          trends.current.set(d.mac, { up: [...t.up, d.upBps].slice(-TREND), down: [...t.down, d.downBps].slice(-TREND) });
        }
        setState(next);
        setOffline(false);
        const rates = next.wans.filter((w) => w.upBps != null && w.downBps != null);
        if (Date.now() - historyAt > HISTORY_MS) {
          const h = await call<History>("lite/history", undefined, signal);
          setDay(h.day.map((b) => ({ ...b, at: b.at * 1000 })));
          if (historyAt === 0) setRecent(h.recent);
          historyAt = Date.now();
        }
        if (rates.length > 0) {
          const point = { at: next.at, up: rates.reduce((n, w) => n + (w.upBps ?? 0), 0), down: rates.reduce((n, w) => n + (w.downBps ?? 0), 0) };
          setRecent((old) => (old.length > 0 && old[old.length - 1].at >= point.at ? old : [...old.filter((p) => p.at > point.at - KEEP_MS), point]));
        }
      } catch (err) {
        if (signal.aborted) return;
        if (err instanceof ApiError && err.status === 401) {
          setAuth("locked");
          return;
        }
        setOffline(true);
      }
      timer = window.setTimeout(tick, POLL_MS);
    };
    void tick();
    document.addEventListener("visibilitychange", tick);
    return () => {
      window.clearTimeout(timer);
      ctl.abort();
      document.removeEventListener("visibilitychange", tick);
    };
  }, [auth]);

  const rename = useCallback(async (mac: string, name: string) => {
    await call("lite/alias", { mac, name });
    setState((old) => old && { ...old, devices: old.devices.map((d) => (d.mac === mac ? { ...d, alias: name || undefined } : d)) });
  }, []);

  const saveSwitch = useCallback(async (port: string, value: Switch | null) => {
    await call("lite/switch", { port, switch: value });
    setState((old) => {
      if (!old) return old;
      const switches = { ...old.switches };
      if (value) switches[port] = { ...value, community: "" };
      else delete switches[port];
      return { ...old, switches };
    });
  }, []);

  const go = (next: Page) => {
    setPage(next);
    window.history.replaceState(null, "", `#${next}`);
    window.scrollTo(0, 0);
  };

  if (auth === "checking") return <main className="login">{offline ? t("連不上路由器") : ""}</main>;
  if (auth === "locked") return <Login onDone={() => setAuth("open")} onLang={switchLang} />;
  if (!state) return <main className="login">{offline ? t("連不上路由器，正在重試") : t("正在讀取")}</main>;

  const { system } = state;
  return (
    <div className="shell">
      <header className="top">
        <span className="brand">
          <HomeLabBrandH size={22} />
        </span>
        <h1>{t(PAGES.find((p) => p.id === page)?.label ?? "")}</h1>
        <p>{system.model || system.host}</p>
        <span className="vitals">
          {system.tempC != null && `${system.tempC.toFixed(0)}°C`}
          <span>{t("可用 {0} MB", Math.round(system.memAvail / 2 ** 20))}</span>
        </span>
        <button type="button" className="icon" onClick={toggleTheme} aria-label={dark ? t("切換為淺色") : t("切換為深色")} title={dark ? t("切換為淺色") : t("切換為深色")}>
          <svg width={16} height={16} viewBox="0 0 20 20" fill="none">
            <circle cx="10" cy="10" r="7.5" stroke="currentColor" strokeWidth="1.6" />
            <path d="M10 2.5A7.5 7.5 0 0 1 10 17.5Z" fill="currentColor" />
          </svg>
        </button>
        <LangButton onLang={switchLang} />
        <button
          type="button"
          className="link"
          onClick={() => {
            void call("auth/logout", {}).then(
              () => setAuth("locked"),
              () => setOffline(true),
            );
          }}
        >
          {t("登出")}
        </button>
      </header>
      <nav className="rail" aria-label={t("頁面")}>
        {PAGES.map(({ id, label, icon: Icon }) => (
          <button key={id} type="button" aria-current={page === id ? "page" : undefined} onClick={() => go(id)}>
            <Icon size={18} active={page === id} />
            <span>{t(label)}</span>
          </button>
        ))}
      </nav>
      <main className="content">
        {offline && (
          <p className="note bad" role="status">
            {t("連不上路由器，下面是最後一次讀到的資料。")}
          </p>
        )}
        {state.notes.map((n) => (
          <p className="note" key={n}>
            {t(n)}
          </p>
        ))}
        {page === "overview" && <Overview state={state} recent={recent} day={day} go={go} />}
        {page === "topology" && <Topology state={state} onSwitch={saveSwitch} />}
        {page === "devices" && <Devices state={state} trends={trends.current} onRename={rename} />}
        {page === "hardware" && <Hardware state={state} />}
        {page === "speed" && <Speed state={state} />}
      </main>
    </div>
  );
}
