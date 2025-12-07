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
