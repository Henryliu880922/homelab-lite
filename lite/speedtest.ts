// The test runs between this browser and Cloudflare. The router only forwards the traffic,
// as it does for any download, so its program needs no extra memory.
const HOST = "https://speed.cloudflare.com";
const SECONDS = 10;
const WARMUP = 2; // seconds left out of the result while the connections speed up
const STREAMS = 5;

export interface SpeedResult {
  at: number;
  latency: number;
  down: number; // bits per second
  up: number;
  line: string;
}
export type Phase = "latency" | "down" | "up";

const drop = (signal: AbortSignal) => {
  if (signal.aborted) throw new DOMException("aborted", "AbortError");
};

async function latency(signal: AbortSignal): Promise<number> {
  const times: number[] = [];
  for (let i = 0; i < 8; i++) {
    const from = performance.now();
    const res = await fetch(`${HOST}/__down?bytes=0`, { signal, cache: "no-store" });
    await res.arrayBuffer();
    times.push(performance.now() - from);
  }
  // The first request also opens the connection.
  return times.slice(1).sort((a, b) => a - b)[3];
}

async function measure(signal: AbortSignal, onRate: (bps: number) => void, stream: (stop: AbortSignal, add: (bytes: number) => void) => Promise<void>): Promise<number> {
  const stop = new AbortController();
  const abort = () => stop.abort();
  signal.addEventListener("abort", abort);
  const start = performance.now();
  let total = 0;
  let base: { at: number; total: number } | null = null;
  let last = { at: start, total: 0 };
  const result = () => (base ? ((total - base.total) * 8000) / Math.max(1, performance.now() - base.at) : 0);
  const timer = window.setInterval(() => {
    const at = performance.now();
    if (!base && at - start >= WARMUP * 1000) base = { at, total };
    onRate(((total - last.total) * 8000) / Math.max(1, at - last.at));
    last = { at, total };
  }, 500);
  let bps = 0;
  const end = window.setTimeout(() => {
    bps = result();
    stop.abort();
  }, SECONDS * 1000);
  try {
    const runs = await Promise.allSettled(Array.from({ length: STREAMS }, () => stream(stop.signal, (n) => (total += n))));
    drop(signal);
    const failed = runs.find((r) => r.status === "rejected" && !stop.signal.aborted);
    if (failed || bps <= 0) throw new Error("speed test failed");
    return bps;
  } finally {
    window.clearInterval(timer);
    window.clearTimeout(end);
    stop.abort();
    signal.removeEventListener("abort", abort);
  }
}

const down = (signal: AbortSignal, onRate: (bps: number) => void) =>
  measure(signal, onRate, async (stop, add) => {
    while (!stop.aborted) {
      const res = await fetch(`${HOST}/__down?bytes=50000000`, { signal: stop, cache: "no-store" });
      if (!res.ok || !res.body) throw new Error(`HTTP ${res.status}`);
      const reader = res.body.getReader();
      for (;;) {
        const { done, value } = await reader.read();
        if (done) break;
        add(value.length);
      }
    }
  });

const up = (signal: AbortSignal, onRate: (bps: number) => void) => {
  const block = new Uint8Array(4 << 20);
  for (let i = 0; i < block.length; i += 65536) crypto.getRandomValues(block.subarray(i, i + 65536));
  return measure(signal, onRate, async (stop, add) => {
    let size = 128 << 10;
    while (!stop.aborted) {
      const from = performance.now();
      const res = await fetch(`${HOST}/__up`, { method: "POST", body: new Blob([block.subarray(0, size)]), signal: stop });
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      await res.arrayBuffer();
      add(size);
      if (performance.now() - from < 300) size = Math.min(block.length, size * 2);
    }
  });
};

export async function runSpeedTest(signal: AbortSignal, on: { phase: (p: Phase) => void; rate: (bps: number) => void }): Promise<Omit<SpeedResult, "line" | "at">> {
  on.phase("latency");
  const ms = await latency(signal);
  on.phase("down");
  const downBps = await down(signal, on.rate);
  on.phase("up");
  on.rate(0);
  const upBps = await up(signal, on.rate);
  return { latency: ms, down: downBps, up: upBps };
}
