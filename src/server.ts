import Fastify from "fastify";
import "./stats/index.js";
import { MetricSource } from "./MetricSource.js";
import { ReadonlyMetric } from "./Metric.js";

const PORT = 3847;

interface NestedStats {
  cpu: { percent: number };
  ram: { percent: number; used_gb: number; total_gb: number };
  gpu: { percent: number; used_gb: number; total_gb: number }[] | null;
  disk: { percent: number; used_gb: number; total_gb: number };
}


function metricsToFlat(extract: (m: ReadonlyMetric) => number | null): Record<string, number> {
  const result: Record<string, number> = {};
  for (const m of MetricSource.allMetrics) {
    result[m.path] = extract(m) ?? m.value;
  }
  return result;
}

function toNested(flat: Record<string, number>): NestedStats {
  const gpuIndices = new Set<number>();
  for (const key of Object.keys(flat)) {
    const match = key.match(/^gpu\/(\d+)\//);
    if (match) gpuIndices.add(parseInt(match[1]));
  }

  const gpuArray = gpuIndices.size > 0
    ? Array.from(gpuIndices).sort((a, b) => a - b).map((i) => ({
        percent: flat[`gpu/${i}/percent`] ?? 0,
        used_gb: flat[`gpu/${i}/used_gb`] ?? 0,
        total_gb: flat[`gpu/${i}/total_gb`] ?? 0,
      }))
    : null;

  return {
    cpu: { percent: flat["cpu/percent"] ?? 0 },
    ram: {
      percent: flat["ram/percent"] ?? 0,
      used_gb: flat["ram/used_gb"] ?? 0,
      total_gb: flat["ram/total_gb"] ?? 0,
    },
    gpu: gpuArray,
    disk: {
      percent: flat["disk/percent"] ?? 0,
      used_gb: flat["disk/used_gb"] ?? 0,
      total_gb: flat["disk/total_gb"] ?? 0,
    },
  };
}

const resourceSchema = {
  type: "object",
  properties: {
    percent: { type: "number" },
    used_gb: { type: "number" },
    total_gb: { type: "number" },
  },
} as const;

const statsSchema = {
  type: "object",
  properties: {
    cpu: { type: "object", properties: { percent: { type: "number" } } },
    ram: resourceSchema,
    gpu: { oneOf: [{ type: "array", items: resourceSchema }, { type: "null" }] },
    disk: resourceSchema,
  },
} as const;

const historySchema = {
  type: "object",
  properties: {
    entries: { type: "array", items: statsSchema },
  },
} as const;

const fastify = Fastify();

function jsonEndpoint<T extends object>(path: string, schema: object, handler: () => T | Promise<T>) {
  const schemaPath = `${path}.schema.json`;
  const responseSchema = {
    ...schema,
    properties: {
      $schema: { type: "string" },
      ...(schema as { properties?: object }).properties,
    },
  };
  const metaSchema = {
    $schema: "http://json-schema.org/draft-07/schema#",
    ...schema,
  };
  fastify.get(`${path}.json`, { schema: { response: { 200: responseSchema } } }, async (req) => ({
    $schema: `http://${req.headers.host}${schemaPath}`,
    ...await handler(),
  }));
  fastify.get(schemaPath, async () => metaSchema);
}

jsonEndpoint("/api/v1/health", { type: "object", properties: { status: { type: "string" } } }, () => ({ status: "ok" }));
jsonEndpoint("/api/v1/current", statsSchema, () => toNested(metricsToFlat((m) => m.value)));
jsonEndpoint("/api/v1/average", statsSchema, () => toNested(metricsToFlat((m) => m.average)));
jsonEndpoint("/api/v1/min", statsSchema, () => toNested(metricsToFlat((m) => m.historyMin)));
jsonEndpoint("/api/v1/max", statsSchema, () => toNested(metricsToFlat((m) => m.historyMax)));

jsonEndpoint("/api/v1/history", historySchema, () => {
  const metrics = MetricSource.allMetrics;
  if (metrics.length === 0) return { entries: [] };
  const len = metrics[0].history.length;
  const entries: NestedStats[] = [];
  for (let i = 0; i < len; i++) {
    const flat: Record<string, number> = {};
    for (const m of metrics) {
      flat[m.path] = m.history[i];
    }
    entries.push(toNested(flat));
  }
  return { entries };
});

MetricSource.startTicking();

fastify.listen({ port: PORT, host: "0.0.0.0" }).then((address) => {
  console.log(`Stats server running at ${address}`);
}).catch((err) => {
  console.error(err);
  process.exit(1);
});
