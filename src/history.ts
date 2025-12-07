import { Stats, getStats } from "./stats/index.js";

export interface HistoryEntry extends Stats {
  timestamp: number;
}

const HISTORY_SIZE = 300; // 5 minutes at 1 sample/second
const history: HistoryEntry[] = [];

export function getHistory(): HistoryEntry[] {
  return history;
}

export function getLatest(): HistoryEntry | null {
  return history.length > 0 ? history[history.length - 1] : null;
}

function aggregate(fn: (vals: number[]) => number): Stats | null {
  if (history.length === 0) return null;

  const cpu: number[] = [];
  const ram = { pct: [] as number[], used: [] as number[], total: [] as number[] };
  const disk = { pct: [] as number[], used: [] as number[], total: [] as number[] };
  const gpus: { pct: number[]; used: number[]; total: number[] }[] = [];

  for (const h of history) {
    cpu.push(h.cpu.percent);
    ram.pct.push(h.ram.percent);
    ram.used.push(h.ram.used_gb);
    ram.total.push(h.ram.total_gb);
    disk.pct.push(h.disk.percent);
    disk.used.push(h.disk.used_gb);
    disk.total.push(h.disk.total_gb);
    if (h.gpu) {
      for (let i = 0; i < h.gpu.length; i++) {
        gpus[i] ??= { pct: [], used: [], total: [] };
        gpus[i].pct.push(h.gpu[i].percent);
        gpus[i].used.push(h.gpu[i].used_gb);
        gpus[i].total.push(h.gpu[i].total_gb);
      }
    }
  }

  return {
    cpu: { percent: fn(cpu) },
    ram: { percent: fn(ram.pct), used_gb: fn(ram.used), total_gb: fn(ram.total) },
    gpu: gpus.length > 0 ? gpus.map((g) => ({ percent: fn(g.pct), used_gb: fn(g.used), total_gb: fn(g.total) })) : null,
    disk: { percent: fn(disk.pct), used_gb: fn(disk.used), total_gb: fn(disk.total) },
  };
}

export const getAverage = () => aggregate((v) => v.reduce((a, b) => a + b, 0) / v.length);
export const getMin = () => aggregate((v) => Math.min(...v));
export const getMax = () => aggregate((v) => Math.max(...v));

const sample = async () => {
  try {
    const stats = await getStats();
    const entry: HistoryEntry = {
      ...stats,
      timestamp: Date.now(),
    };
    history.push(entry);
    if (history.length > HISTORY_SIZE) {
      history.shift();
    }
  } catch (err) {
    console.error("Failed to sample stats:", err);
  }
};

sample();
setInterval(sample, 1000);
