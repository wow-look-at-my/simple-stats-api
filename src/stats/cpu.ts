import { readFile } from "fs/promises";

const PROC = process.env.HOST_PROC || "/proc";

export async function getCpuPercent(): Promise<number> {
  const stat1 = await readFile(`${PROC}/stat`, "utf-8");
  const line1 = stat1.split("\n")[0].split(/\s+/).slice(1, 8).map(Number);

  await new Promise((r) => setTimeout(r, 100));

  const stat2 = await readFile(`${PROC}/stat`, "utf-8");
  const line2 = stat2.split("\n")[0].split(/\s+/).slice(1, 8).map(Number);

  const idle1 = line1[3] + line1[4];
  const idle2 = line2[3] + line2[4];
  const total1 = line1.reduce((a, b) => a + b, 0);
  const total2 = line2.reduce((a, b) => a + b, 0);

  const idleDelta = idle2 - idle1;
  const totalDelta = total2 - total1;

  return Math.round((1 - idleDelta / totalDelta) * 100 * 10) / 10;
}
