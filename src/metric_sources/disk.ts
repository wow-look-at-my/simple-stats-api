import { statfs, readFile } from "fs/promises";
import { MetricSource, ConstantMetric, ValueType } from "../metrics/index.js";

const PROC = process.env.HOST_PROC || "/proc";
const SECTOR_SIZE = 512;
const SAMPLES_PER_MINUTE = 60;

class DiskSource extends MetricSource {
  private percent = this.variable("disk/percent", ValueType.Percent, [0, 100]);
  private used = this.variable("disk/used", ValueType.Bytes);
  private total: ConstantMetric | null = null;

  private readRate = this.variable("disk/io/read_rate", ValueType.Bytes);
  private writeRate = this.variable("disk/io/write_rate", ValueType.Bytes);
  private read1m = this.variable("disk/io/read_1m", ValueType.Bytes);
  private write1m = this.variable("disk/io/write_1m", ValueType.Bytes);

  private prevRead = 0;
  private prevWrite = 0;
  private readDeltas: number[] = [];
  private writeDeltas: number[] = [];

  async update() {
    const stats = await statfs("/host/mnt/user");
    const total = stats.blocks * stats.bsize;
    const free = stats.bfree * stats.bsize;
    const used = total - free;

    if (!this.total) this.total = this.constant("disk/total", total, ValueType.Bytes);

    this.percent.updateValue((used / total) * 100);
    this.used.updateValue(used);

    await this.updateIo();
  }

  private async updateIo() {
    const diskstats = await readFile(`${PROC}/diskstats`, "utf-8");
    let totalRead = 0;
    let totalWrite = 0;

    for (const line of diskstats.split("\n")) {
      const parts = line.trim().split(/\s+/);
      if (parts.length < 14) continue;

      const name = parts[2];
      // Only count physical disks, not partitions or virtual devices
      if (!/^(sd[a-z]+|nvme\d+n\d+|vd[a-z]+)$/.test(name)) continue;

      const sectorsRead = Number(parts[5]);
      const sectorsWritten = Number(parts[9]);
      totalRead += sectorsRead * SECTOR_SIZE;
      totalWrite += sectorsWritten * SECTOR_SIZE;
    }

    if (this.prevRead > 0) {
      const readDelta = totalRead - this.prevRead;
      const writeDelta = totalWrite - this.prevWrite;

      this.readRate.updateValue(readDelta);
      this.writeRate.updateValue(writeDelta);

      this.readDeltas.push(readDelta);
      this.writeDeltas.push(writeDelta);
      if (this.readDeltas.length > SAMPLES_PER_MINUTE) this.readDeltas.shift();
      if (this.writeDeltas.length > SAMPLES_PER_MINUTE) this.writeDeltas.shift();

      this.read1m.updateValue(this.readDeltas.reduce((a, b) => a + b, 0));
      this.write1m.updateValue(this.writeDeltas.reduce((a, b) => a + b, 0));
    }

    this.prevRead = totalRead;
    this.prevWrite = totalWrite;
  }
}

MetricSource.register(new DiskSource());
