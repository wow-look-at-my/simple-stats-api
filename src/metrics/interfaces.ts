export enum MetricType {
  Constant = "constant",
  Variable = "variable",
}

export enum ValueType {
  Percent = "percent",
  Bytes = "bytes",
  Time = "time",
  Count = "count",
}

export type Range = readonly [number, number];

export interface IMetricJson {
  value: number;
  valueType: ValueType;
  rangePossible: Range | null;
  rangeObserved: Range;
  percent: number | null;
  history: readonly number[];
  avg: number | null;
  stddev: number | null;
}

export interface IReadonlyMetric {
  readonly type: MetricType;
  readonly path: string;
  readonly value: number;
  readonly valueType: ValueType;
  readonly rangePossible: Range | null;
  toJson(): IMetricJson;
}

export interface IValueHistory {
  readonly history: readonly number[];
  readonly avg: number | null;
  readonly stddev: number | null;
  readonly observedMin: number | null;
  readonly observedMax: number | null;
}

export interface IReadonlyVariableMetric extends IReadonlyMetric {
  readonly history: IValueHistory;
}
