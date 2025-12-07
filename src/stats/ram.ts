import { readFile } from "fs/promises";
import { MetricSource } from "../MetricSource.js";

const PROC = process.env.HOST_PROC || "/proc";

class RamSource extends MetricSource {
  private percent = this.metric("ram/percent", 0, 100);
  private usedGb = this.metric("ram/used_gb", 0, null);
  private totalGb = this.metric("ram/total_gb", null, null);

  async update() {
    const meminfo = await readFile(`${PROC}/meminfo`, "utf-8");
    const lines = meminfo.split("\n");
    const getValue = (name: string) => {
      const line = lines.find((l) => l.startsWith(name));
      return line ? parseInt(line.split(/\s+/)[1]) : 0;
    };

    const total = getValue("MemTotal:");
    const available = getValue("MemAvailable:");
    const used = total - available;

    this.percent.updateValue((used / total) * 100);
    this.usedGb.updateValue(used / 1024 / 1024);
    this.totalGb.updateValue(total / 1024 / 1024);
  }
}

MetricSource.register(new RamSource());
