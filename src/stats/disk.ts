import { statfs } from "fs/promises";
import { MetricSource } from "../MetricSource.js";

class DiskSource extends MetricSource {
  private percent = this.metric("disk/percent", 0, 100);
  private usedGb = this.metric("disk/used_gb", 0, null);
  private totalGb = this.metric("disk/total_gb", null, null);

  async update() {
    const stats = await statfs("/host/mnt/user");
    const total = stats.blocks * stats.bsize;
    const free = stats.bfree * stats.bsize;
    const used = total - free;

    this.percent.updateValue((used / total) * 100);
    this.usedGb.updateValue(used / 1024 / 1024 / 1024);
    this.totalGb.updateValue(total / 1024 / 1024 / 1024);
  }
}

MetricSource.register(new DiskSource());
