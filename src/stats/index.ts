import { getCpuPercent } from "./cpu.js";
import { getRamStats, RamStats } from "./ram.js";
import { getGpuStats, GpuStats } from "./gpu.js";
import { getDiskStats, DiskStats } from "./disk.js";

export interface Stats {
  cpu: {
    percent: number;
  };
  ram: RamStats;
  gpu: GpuStats[] | null;
  disk: DiskStats;
}

export async function getStats(): Promise<Stats> {
  const [cpuPercent, ram, disk] = await Promise.all([getCpuPercent(), getRamStats(), getDiskStats()]);
  const gpu = getGpuStats();

  return {
    cpu: { percent: cpuPercent },
    ram,
    gpu,
    disk,
  };
}
