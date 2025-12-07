import { statfs } from "fs/promises";
import { MetricSource, ConstantMetric, ValueType } from "../metrics/index.js";

class DiskSource extends MetricSource {
  private percent = this.variable("disk/percent", ValueType.Percent, [0, 100]);
  private used = this.variable("disk/used", ValueType.Bytes);
  private total: ConstantMetric | null = null;

  async update() {
    const stats = await statfs("/host/mnt/user");
    const total = stats.blocks * stats.bsize;
    const free = stats.bfree * stats.bsize;
    const used = total - free;

    if (!this.total) this.total = this.constant("disk/total", total, ValueType.Bytes);

    this.percent.updateValue((used / total) * 100);
    this.used.updateValue(used);
  }
}

MetricSource.register(new DiskSource());
