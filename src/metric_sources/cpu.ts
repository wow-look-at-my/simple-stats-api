import { readFile } from "fs/promises";
import { cpus } from "os";
import { MetricSource, ValueType } from "../metrics/index.js";

const PROC = process.env.HOST_PROC || "/proc";
const CORE_COUNT = cpus().length;

class CpuSource extends MetricSource {
  private percent = this.variable("cpu/percent", ValueType.Percent, [0, CORE_COUNT * 100]);
  private prevIdle = 0;
  private prevTotal = 0;

  async update() {
    const stat = await readFile(`${PROC}/stat`, "utf-8");
    const values = stat.split("\n")[0].split(/\s+/).slice(1, 8).map(Number);

    const idle = values[3] + values[4];
    const total = values.reduce((a, b) => a + b, 0);

    if (this.prevTotal > 0) {
      const idleDelta = idle - this.prevIdle;
      const totalDelta = total - this.prevTotal;
      this.percent.updateValue((1 - idleDelta / totalDelta) * 100 * CORE_COUNT);
    }

    this.prevIdle = idle;
    this.prevTotal = total;
  }
}

MetricSource.register(new CpuSource());
