import { ValueType, Range } from "./interfaces.js";
import { VariableMetric } from "./VariableMetric.js";
import { ConstantMetric } from "./ConstantMetric.js";
import { HISTORY_SIZE } from "./ValueHistory.js";

export abstract class MetricSource implements AsyncDisposable {
  static #variableMetrics: VariableMetric[] = [];
  static #constantMetrics: ConstantMetric[] = [];
  static #sources: MetricSource[] = [];
  static #intervalSeconds = 1;
  static #lastSampleTime: Date | null = null;

  static get variableMetrics(): readonly VariableMetric[] { return this.#variableMetrics; }
  static get constantMetrics(): readonly ConstantMetric[] { return this.#constantMetrics; }
  static get intervalSeconds() { return this.#intervalSeconds; }
  static get lastSampleTime() { return this.#lastSampleTime; }
  static get maxHistorySize() { return HISTORY_SIZE; }

  static register(source: MetricSource) {
    this.#sources.push(source);
  }

  static async tick() {
    await Promise.all(this.#sources.map(async (s) => {
      try {
        await s.update();
      } catch (err) {
        console.error("Source update failed:", err);
      }
    }));
    this.#lastSampleTime = new Date();
  }

  protected variable(path: string, valueType: ValueType, rangePossible: Range | null = null): VariableMetric {
    const m = new VariableMetric(path, valueType, rangePossible);
    MetricSource.#variableMetrics.push(m);
    return m;
  }

  protected constant(path: string, value: number, valueType: ValueType, rangePossible: Range | null = null): ConstantMetric {
    const m = new ConstantMetric(path, value, valueType, rangePossible);
    MetricSource.#constantMetrics.push(m);
    return m;
  }

  abstract update(): Promise<void>;

  async [Symbol.asyncDispose](): Promise<void> {}
}

MetricSource.tick();
setInterval(() => MetricSource.tick(), MetricSource.intervalSeconds * 1000);
