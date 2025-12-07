const HISTORY_SIZE = 300;

export interface ReadonlyMetric {
  readonly path: string;
  readonly min: number | null;
  readonly max: number | null;
  readonly value: number;
  readonly history: readonly number[];
  readonly average: number | null;
  readonly historyMin: number | null;
  readonly historyMax: number | null;
}

export class Metric implements ReadonlyMetric {
  #value = 0;
  #history: number[] = [];
  #cachedAverage: number | null = null;
  #cachedMin: number | null = null;
  #cachedMax: number | null = null;

  constructor(
    public readonly path: string,
    public readonly min: number | null,
    public readonly max: number | null,
  ) {}

  get value() { return this.#value; }
  get history(): readonly number[] { return this.#history; }

  get average() {
    if (this.#cachedAverage === null) this.#recalculate();
    return this.#cachedAverage;
  }

  get historyMin() {
    if (this.#cachedMin === null) this.#recalculate();
    return this.#cachedMin;
  }

  get historyMax() {
    if (this.#cachedMax === null) this.#recalculate();
    return this.#cachedMax;
  }

  updateValue(v: number) {
    this.#value = v;
    this.#history.push(v);
    if (this.#history.length > HISTORY_SIZE) {
      this.#history.shift();
    }
    this.#cachedAverage = null;
    this.#cachedMin = null;
    this.#cachedMax = null;
  }

  #recalculate() {
    if (this.#history.length === 0 || this.min === null) {
      return;
    }

    let sum = 0;
    let min = this.#history[0];
    let max = this.#history[0];

    for (const v of this.#history) {
      sum += v;
      if (v < min) min = v;
      if (v > max) max = v;
    }

    this.#cachedAverage = sum / this.#history.length;
    this.#cachedMin = min;
    this.#cachedMax = max;
  }
}
