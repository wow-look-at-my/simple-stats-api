import { Metric, ReadonlyMetric } from "./Metric.js";

export abstract class MetricSource implements AsyncDisposable {
  static #allMetrics: Metric[] = [];
  static #sources: MetricSource[] = [];

  static get allMetrics(): readonly ReadonlyMetric[] { return this.#allMetrics; }

  static register(source: MetricSource) {
    this.#sources.push(source);
  }

  static async sample() {
    await Promise.all(this.#sources.map(async (s) => {
      try {
        await s.update();
      } catch (err) {
        console.error("Source update failed:", err);
      }
    }));
  }

  protected metric(path: string, min: number | null, max: number | null): Metric {
    const m = new Metric(path, min, max);
    MetricSource.#allMetrics.push(m);
    return m;
  }

  abstract update(): Promise<void>;

  async [Symbol.asyncDispose](): Promise<void> {}

  static startTicking(intervalSeconds = 1) {
    this.sample();
    setInterval(() => this.sample(), intervalSeconds * 1000);
  }
}
