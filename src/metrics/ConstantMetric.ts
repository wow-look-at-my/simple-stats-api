import { IReadonlyMetric, IMetricJson, MetricType, ValueType, Range } from "./interfaces.js";

export class ConstantMetric implements IReadonlyMetric {
  readonly type = MetricType.Constant;

  constructor(
    public readonly path: string,
    public readonly value: number,
    public readonly valueType: ValueType,
    public readonly rangePossible: Range | null = null,
  ) {}

  toJson(): IMetricJson {
    const percent = this.rangePossible
      ? (this.value - this.rangePossible[0]) / (this.rangePossible[1] - this.rangePossible[0]) * 100
      : null;
    return {
      value: this.value,
      valueType: this.valueType,
      rangePossible: this.rangePossible,
      rangeObserved: [this.value, this.value],
      percent,
      history: [],
      avg: this.value,
      stddev: 0,
    };
  }
}
