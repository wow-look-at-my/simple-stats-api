import { IReadonlyVariableMetric, IMetricJson, MetricType, ValueType, Range } from "./interfaces.js";
import { ValueHistory } from "./ValueHistory.js";

export class VariableMetric implements IReadonlyVariableMetric {
  readonly type = MetricType.Variable;
  #value = 0;
  readonly #history = new ValueHistory();

  constructor(
    public readonly path: string,
    public readonly valueType: ValueType,
    public readonly rangePossible: Range | null = null,
  ) {}

  get value() { return this.#value; }
  get history() { return this.#history; }

  updateValue(v: number) {
    this.#value = v;
    this.#history.sample(v);
  }

  toJson(): IMetricJson {
    const h = this.#history;
    const percent = this.rangePossible
      ? (this.#value - this.rangePossible[0]) / (this.rangePossible[1] - this.rangePossible[0]) * 100
      : null;
    return {
      value: this.#value,
      valueType: this.valueType,
      rangePossible: this.rangePossible,
      rangeObserved: [h.observedMin ?? this.#value, h.observedMax ?? this.#value],
      percent,
      history: h.history.slice(1),
      avg: h.avg,
      stddev: h.stddev,
    };
  }
}
