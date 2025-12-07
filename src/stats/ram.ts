import { readFile } from "fs/promises";

const PROC = process.env.HOST_PROC || "/proc";

export interface RamStats {
  percent: number;
  used_gb: number;
  total_gb: number;
}

export async function getRamStats(): Promise<RamStats> {
  const meminfo = await readFile(`${PROC}/meminfo`, "utf-8");
  const lines = meminfo.split("\n");
  const getValue = (name: string) => {
    const line = lines.find((l) => l.startsWith(name));
    return line ? parseInt(line.split(/\s+/)[1]) : 0;
  };

  const total = getValue("MemTotal:");
  const available = getValue("MemAvailable:");
  const used = total - available;

  return {
    percent: Math.round((used / total) * 100 * 10) / 10,
    used_gb: Math.round((used / 1024 / 1024) * 10) / 10,
    total_gb: Math.round((total / 1024 / 1024) * 10) / 10,
  };
}
