import { useEffect, useRef, useState } from "react";
import type { State } from "./api";
import { rate } from "./format";
import { runSpeedTest, type Phase, type SpeedResult } from "./speedtest";
import { currentLang, localeTag, t } from "./i18n";

const KEY = "homelab-lite-speed";
const PHASE: Record<Phase, string> = { latency: "正在測延遲，點一下停止", down: "正在測下載，點一下停止", up: "正在測上傳，點一下停止" };

function saved(): SpeedResult[] {
  try {
    const list: unknown = JSON.parse(localStorage.getItem(KEY) ?? "[]");
    return Array.isArray(list) ? (list as SpeedResult[]) : [];
  } catch {
    return [];
  }
}

export function Speed({ state }: { state: State }) {
  const [phase, setPhase] = useState<Phase | null>(null);
  const [bps, setBps] = useState(0);
  const [error, setError] = useState("");
  const [history, setHistory] = useState(saved);
  const ctl = useRef<AbortController | null>(null);
  const peaks = useRef(new Map<string, number>());

  // The line that carried the most during the download is the one that was tested.
  useEffect(() => {
    if (phase !== "down") return;
    for (const w of state.wans) peaks.current.set(w.name, Math.max(peaks.current.get(w.name) ?? 0, w.downBps ?? 0));
  }, [state, phase]);
  useEffect(() => () => ctl.current?.abort(), []);

  const start = async () => {
    const run = new AbortController();
    ctl.current = run;
    peaks.current.clear();
    setError("");
    setBps(0);
    try {
      const r = await runSpeedTest(run.signal, { phase: setPhase, rate: setBps });
      const [line, peak] = [...peaks.current].sort((a, b) => b[1] - a[1])[0] ?? ["", 0];
      const next = [{ ...r, at: Date.now(), line: peak > r.down / 3 ? line : "" }, ...history].slice(0, 10);
      setHistory(next);
      localStorage.setItem(KEY, JSON.stringify(next));
    } catch {
      if (!run.signal.aborted) setError("測速沒有完成。可能是 Cloudflare 暫時限制了次數，或被 AdGuard Home 擋住，請稍後再試。");
    } finally {
      if (ctl.current === run) {
        ctl.current = null;
        setPhase(null);
      }
    }
  };
  const latest = history[0];
  return (
    <div className="sections page speed">
      <section>
        <button type="button" className={phase ? "go busy" : "go"} onClick={() => (phase ? ctl.current?.abort() : void start())}>
          {phase ? (
            <>
              <b className={phase === "up" ? "up" : "down"}>{phase === "latency" ? "…" : rate(bps)}</b>
              <span>{t(PHASE[phase])}</span>
            </>
          ) : (
            <>
              <b>GO</b>
              <span>{t("開始測速")}</span>
            </>
          )}
        </button>
        {error && (
          <p className="bad" role="alert">
            {t(error)}
          </p>
        )}
        {!phase && latest && (
          <dl className="result">
            <div>
              <dt>{t("下載")}</dt>
              <dd className="down">{rate(latest.down)}</dd>
            </div>
            <div>
              <dt>{t("上傳")}</dt>
              <dd className="up">{rate(latest.up)}</dd>
            </div>
            <div>
              <dt>{t("延遲")}</dt>
              <dd>{latest.latency.toFixed(0)} ms</dd>
            </div>
          </dl>
        )}
        <p className="hint">
          {t("測的是這台電腦或手機到 Cloudflare 的速度，約 25 秒，速度越快，用掉的流量越多：1 Gbps 的線路光下載就約 1.3 GB。用 Wi-Fi 測，結果會受 Wi-Fi 影響。走哪一條外網由路由器的分流規則決定。")}
        </p>
      </section>
      {history.length > 0 && (
        <section>
          <h2>
            {t("測速紀錄")}
            <small>{t("只存在這個瀏覽器")}</small>
          </h2>
          <table className="plain">
            <thead>
              <tr>
                <th>{t("時間")}</th>
                <th className="num">{t("下載")}</th>
                <th className="num">{t("上傳")}</th>
                <th className="num">{t("延遲")}</th>
                <th>{t("外網")}</th>
              </tr>
            </thead>
            <tbody>
              {history.map((r) => (
                <tr key={r.at}>
                  <td>{new Date(r.at).toLocaleString(localeTag(), { month: currentLang() === "en" ? "short" : "numeric", day: "numeric", hour: "2-digit", minute: "2-digit", hour12: false })}</td>
                  <td className="num down">{rate(r.down)}</td>
                  <td className="num up">{rate(r.up)}</td>
                  <td className="num">{r.latency.toFixed(0)} ms</td>
                  <td>{r.line || "—"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </section>
      )}
    </div>
  );
}
