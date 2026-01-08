import koffi from "koffi";
import { MetricSource, VariableMetric, ValueType } from "../metrics/index.js";

let nvmlShutdown: (() => number) | null = null;
let nvmlDeviceGetUtilizationRates: ((device: unknown, util: { gpu: number; memory: number }) => number) | null = null;
let nvmlDeviceGetMemoryInfo: ((device: unknown, mem: { total: bigint; free: bigint; used: bigint }) => number) | null = null;
let nvmlDeviceGetTemperature: ((device: unknown, sensor: number, temp: number[]) => number) | null = null;
let nvmlDeviceGetFanSpeed: ((device: unknown, speed: number[]) => number) | null = null;
let shutdownCalled = false;

const NVML_TEMPERATURE_GPU = 0;

class GpuSource extends MetricSource {
  private utilization: VariableMetric;
  private vram: VariableMetric;
  private temperature: VariableMetric;
  private fanSpeed: VariableMetric;

  constructor(private index: number, private handle: unknown, totalVram: number) {
    super();
    this.utilization = this.variable(`gpu/${index}/utilization`, ValueType.Percent, [0, 100]);
    this.vram = this.variable(`gpu/${index}/vram`, ValueType.Bytes, [0, totalVram]);
    this.temperature = this.variable(`gpu/${index}/temperature`, ValueType.Count, [0, 100]);
    this.fanSpeed = this.variable(`gpu/${index}/fan_speed`, ValueType.Percent, [0, 100]);
  }

  async update() {
    if (!nvmlDeviceGetUtilizationRates || !nvmlDeviceGetMemoryInfo) return;

    const utilization = { gpu: 0, memory: 0 };
    if (nvmlDeviceGetUtilizationRates(this.handle, utilization) === 0) {
      this.utilization.updateValue(utilization.gpu);
    }

    const memInfo = { total: 0n, free: 0n, used: 0n };
    if (nvmlDeviceGetMemoryInfo(this.handle, memInfo) === 0) {
      this.vram.updateValue(Number(memInfo.used));
    }

    if (nvmlDeviceGetTemperature) {
      const temp = [0];
      if (nvmlDeviceGetTemperature(this.handle, NVML_TEMPERATURE_GPU, temp) === 0) {
        this.temperature.updateValue(temp[0]);
      }
    }

    if (nvmlDeviceGetFanSpeed) {
      const speed = [0];
      if (nvmlDeviceGetFanSpeed(this.handle, speed) === 0) {
        this.fanSpeed.updateValue(speed[0]);
      }
    }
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
  nvmlDeviceGetTemperature = nvml.func("int nvmlDeviceGetTemperature(nvmlDevice_t device, uint sensorType, _Out_ uint* temp)");
  nvmlDeviceGetFanSpeed = nvml.func("int nvmlDeviceGetFanSpeed(nvmlDevice_t device, _Out_ uint* speed)");

  if (nvmlInit() === 0) {
    const countPtr = [0];
    if (nvmlDeviceGetCount(countPtr) === 0) {
      for (let i = 0; i < countPtr[0]; i++) {
        const devicePtr: unknown[] = [null];
        if (nvmlDeviceGetHandleByIndex(i, devicePtr) === 0) {
          const memInfo = { total: 0n, free: 0n, used: 0n };
          if (nvmlDeviceGetMemoryInfo(devicePtr[0], memInfo) === 0) {
            MetricSource.register(new GpuSource(i, devicePtr[0], Number(memInfo.total)));
          }
        }
      }
    }
  }
} catch (err) {
  console.log("NVML not available:", err);
}
