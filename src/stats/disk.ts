import { statfs } from "fs/promises";

export interface DiskStats {
  percent: number;
  used_gb: number;
  total_gb: number;
}

export async function getDiskStats(): Promise<DiskStats> {
  const stats = await statfs("/host/mnt/user");
  const total = stats.blocks * stats.bsize;
  const free = stats.bfree * stats.bsize;
  const used = total - free;

  return {
    percent: Math.round((used / total) * 100 * 10) / 10,
    used_gb: Math.round((used / 1024 / 1024 / 1024) * 10) / 10,
    total_gb: Math.round((total / 1024 / 1024 / 1024) * 10) / 10,
  };
}
