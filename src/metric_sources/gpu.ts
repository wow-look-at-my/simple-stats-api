import koffi from "koffi";
import { MetricSource, VariableMetric, ConstantMetric, ValueType } from "../metrics/index.js";

let nvmlShutdown: (() => number) | null = null;
let nvmlDeviceGetUtilizationRates: ((device: unknown, util: { gpu: number; memory: number }) => number) | null = null;
let nvmlDeviceGetMemoryInfo: ((device: unknown, mem: { total: bigint; free: bigint; used: bigint }) => number) | null = null;
let shutdownCalled = false;

class GpuSource extends MetricSource {
  private percent: VariableMetric;
  private used: VariableMetric;
  private total: ConstantMetric | null = null;

  constructor(private index: number, private handle: unknown) {
    super();
    this.percent = this.variable(`gpu/${index}/percent`, ValueType.Percent, [0, 100]);
    this.used = this.variable(`gpu/${index}/used`, ValueType.Bytes);
  }

  async update() {
    if (!nvmlDeviceGetUtilizationRates || !nvmlDeviceGetMemoryInfo) return;

    const utilization = { gpu: 0, memory: 0 };
    if (nvmlDeviceGetUtilizationRates(this.handle, utilization) !== 0) return;

    const memInfo = { total: 0n, free: 0n, used: 0n };
    if (nvmlDeviceGetMemoryInfo(this.handle, memInfo) !== 0) return;

    if (!this.total) this.total = this.constant(`gpu/${this.index}/total`, Number(memInfo.total), ValueType.Bytes);

    this.percent.updateValue(utilization.gpu);
    this.used.updateValue(Number(memInfo.used));
  }

  async [Symbol.asyncDispose]() {
    if (nvmlShutdown && !shutdownCalled) {
      shutdownCalled = true;
      nvmlShutdown();
    }
  }
}

try {
  const nvml = koffi.load("/usr/lib/x86_64-linux-gnu/libnvidia-ml.so.1");
  const nvmlDevice_t = koffi.pointer("nvmlDevice_t", koffi.opaque());
  const nvmlUtilization_t = koffi.struct("nvmlUtilization_t", { gpu: "uint", memory: "uint" });
  const nvmlMemory_t = koffi.struct("nvmlMemory_t", { total: "uint64", free: "uint64", used: "uint64" });

  const nvmlInit = nvml.func("int nvmlInit_v2()");
  nvmlShutdown = nvml.func("int nvmlShutdown()");
  const nvmlDeviceGetCount = nvml.func("int nvmlDeviceGetCount_v2(_Out_ uint* deviceCount)");
  const nvmlDeviceGetHandleByIndex = nvml.func("int nvmlDeviceGetHandleByIndex_v2(uint index, _Out_ nvmlDevice_t* device)");
  nvmlDeviceGetUtilizationRates = nvml.func("int nvmlDeviceGetUtilizationRates(nvmlDevice_t device, _Out_ nvmlUtilization_t* utilization)");
  nvmlDeviceGetMemoryInfo = nvml.func("int nvmlDeviceGetMemoryInfo(nvmlDevice_t device, _Out_ nvmlMemory_t* memory)");

  if (nvmlInit() === 0) {
    const countPtr = [0];
    if (nvmlDeviceGetCount(countPtr) === 0) {
      for (let i = 0; i < countPtr[0]; i++) {
        const devicePtr: unknown[] = [null];
        if (nvmlDeviceGetHandleByIndex(i, devicePtr) === 0) {
          MetricSource.register(new GpuSource(i, devicePtr[0]));
        }
      }
    }
  }
} catch (err) {
  console.log("NVML not available:", err);
}
