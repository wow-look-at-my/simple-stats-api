import { MetricSource, ValueType } from "../metrics/index.js";

class SelfSource extends MetricSource {
  private heapUsed = this.variable("self/heap_used", ValueType.Bytes);
  private rss = this.variable("self/rss", ValueType.Bytes);

  async update() {
    const mem = process.memoryUsage();
    this.heapUsed.updateValue(mem.heapUsed);
    this.rss.updateValue(mem.rss);
  }
}

MetricSource.register(new SelfSource());
