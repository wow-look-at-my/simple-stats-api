import koffi from "koffi";

export interface GpuStats {
  percent: number;
  used_gb: number;
  total_gb: number;
}

let initialized = false;
let deviceHandle: unknown = null;
let nvmlShutdown: (() => number) | null = null;
let nvmlDeviceGetUtilizationRates: ((device: unknown, util: { gpu: number; memory: number }) => number) | null = null;
let nvmlDeviceGetMemoryInfo: ((device: unknown, mem: { total: bigint; free: bigint; used: bigint }) => number) | null = null;

try {
  const nvml = koffi.load("/usr/lib/x86_64-linux-gnu/libnvidia-ml.so.1");
  const nvmlDevice_t = koffi.pointer("nvmlDevice_t", koffi.opaque());
  const nvmlUtilization_t = koffi.struct("nvmlUtilization_t", { gpu: "uint", memory: "uint" });
  const nvmlMemory_t = koffi.struct("nvmlMemory_t", { total: "uint64", free: "uint64", used: "uint64" });

  const nvmlInit = nvml.func("int nvmlInit_v2()");
  nvmlShutdown = nvml.func("int nvmlShutdown()");
  const nvmlDeviceGetHandleByIndex = nvml.func("int nvmlDeviceGetHandleByIndex_v2(uint index, _Out_ nvmlDevice_t* device)");
  nvmlDeviceGetUtilizationRates = nvml.func("int nvmlDeviceGetUtilizationRates(nvmlDevice_t device, _Out_ nvmlUtilization_t* utilization)");
  nvmlDeviceGetMemoryInfo = nvml.func("int nvmlDeviceGetMemoryInfo(nvmlDevice_t device, _Out_ nvmlMemory_t* memory)");

  if (nvmlInit() === 0) {
    const devicePtr: unknown[] = [null];
    if (nvmlDeviceGetHandleByIndex(0, devicePtr) === 0) {
      deviceHandle = devicePtr[0];
      initialized = true;
    }
  }

  if (initialized) {
    process.on("exit", () => nvmlShutdown?.());
    process.on("SIGINT", () => { nvmlShutdown?.(); process.exit(0); });
    process.on("SIGTERM", () => { nvmlShutdown?.(); process.exit(0); });
  }
} catch (err) {
  console.log("NVML not available:", err);
}

export function getGpuStats(): GpuStats | null {
  if (!initialized || !deviceHandle || !nvmlDeviceGetUtilizationRates || !nvmlDeviceGetMemoryInfo) {
    return null;
  }

  const utilization = { gpu: 0, memory: 0 };
  if (nvmlDeviceGetUtilizationRates(deviceHandle, utilization) !== 0) return null;

  const memInfo = { total: 0n, free: 0n, used: 0n };
  if (nvmlDeviceGetMemoryInfo(deviceHandle, memInfo) !== 0) return null;

  return {
    percent: utilization.gpu,
    used_gb: Math.round((Number(memInfo.used) / 1024 / 1024 / 1024) * 10) / 10,
    total_gb: Math.round((Number(memInfo.total) / 1024 / 1024 / 1024) * 10) / 10,
  };
}
