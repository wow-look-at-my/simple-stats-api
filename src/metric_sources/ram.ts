import { readFile } from "fs/promises";
import { MetricSource, ConstantMetric, ValueType } from "../metrics/index.js";

const PROC = process.env.HOST_PROC || "/proc";
const KB = 1024;

class RamSource extends MetricSource {
  private percent = this.variable("ram/percent", ValueType.Percent, [0, 100]);
  private used = this.variable("ram/used", ValueType.Bytes);
  private total: ConstantMetric | null = null;

  async update() {
    const meminfo = await readFile(`${PROC}/meminfo`, "utf-8");
    const lines = meminfo.split("\n");
    const getValue = (name: string) => {
      const line = lines.find((l) => l.startsWith(name));
      return line ? parseInt(line.split(/\s+/)[1]) * KB : 0;
    };

    const total = getValue("MemTotal:");
    const available = getValue("MemAvailable:");
    const used = total - available;

    if (!this.total) this.total = this.constant("ram/total", total, ValueType.Bytes);

    this.percent.updateValue((used / total) * 100);
    this.used.updateValue(used);
  }
}

MetricSource.register(new RamSource());
