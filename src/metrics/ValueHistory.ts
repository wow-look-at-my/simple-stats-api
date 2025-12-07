import { IValueHistory } from "./interfaces.js";

export const HISTORY_SIZE = 300;

export class ValueHistory implements IValueHistory {
  #history: number[] = [];
  #observedMin: number | null = null;
  #observedMax: number | null = null;
  #cachedAvg: number | null = null;
  #cachedStddev: number | null = null;

  get history(): readonly number[] { return this.#history; }
  get observedMin() { return this.#observedMin; }
  get observedMax() { return this.#observedMax; }

  get avg() {
    if (this.#cachedAvg === null) this.#recalculate();
    return this.#cachedAvg;
  }

  get stddev() {
    if (this.#cachedStddev === null) this.#recalculate();
    return this.#cachedStddev;
  }

  sample(value: number) {
    this.#history.unshift(value);
    if (this.#history.length > HISTORY_SIZE) {
      this.#history.pop();
    }
    if (this.#observedMin === null || value < this.#observedMin) {
      this.#observedMin = value;
    }
    if (this.#observedMax === null || value > this.#observedMax) {
      this.#observedMax = value;
    }
    this.#cachedAvg = null;
    this.#cachedStddev = null;
  }

  #recalculate() {
    if (this.#history.length === 0) return;

    let sum = 0;
    for (const v of this.#history) {
      sum += v;
    }
    const avg = sum / this.#history.length;

    let sumSq = 0;
    for (const v of this.#history) {
      sumSq += (v - avg) ** 2;
    }

    this.#cachedAvg = avg;
    this.#cachedStddev = Math.sqrt(sumSq / this.#history.length);
  }
}
