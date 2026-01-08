import Fastify from "fastify";
import "./metric_sources/index.js";
import { MetricSource, IReadonlyMetric, ValueType } from "./metrics/index.js";

const PORT = 3847;

const metricJsonSchema = {
  type: "object",
  additionalProperties: false,
  required: ["value", "valueType", "rangePossible", "rangeObserved", "percent", "history", "avg", "stddev"],
  properties: {
    value: { type: "number" },
    valueType: { type: "string", enum: Object.values(ValueType) },
    rangePossible: {
      oneOf: [
        { type: "null" },
        { type: "array", items: { type: "number" }, minItems: 2, maxItems: 2 },
      ],
    },
    rangeObserved: { type: "array", items: { type: "number" }, minItems: 2, maxItems: 2 },
    percent: { oneOf: [{ type: "null" }, { type: "number" }] },
    history: { type: "array", items: { type: "number" } },
    avg: { oneOf: [{ type: "null" }, { type: "number" }] },
    stddev: { oneOf: [{ type: "null" }, { type: "number" }] },
  },
} as const;

function buildNestedSchema(metrics: IReadonlyMetric[]): Record<string, unknown> {
  const result: Record<string, unknown> = {};

  for (const m of metrics) {
    const parts = m.path.split("/");
    let current = result;
    for (let i = 0; i < parts.length - 1; i++) {
      const key = parts[i];
      const nextKey = parts[i + 1];
      const isNextIndex = /^\d+$/.test(nextKey);
      if (isNextIndex) {
        current[key] ??= { type: "array", items: { type: "object", additionalProperties: false, properties: {} } };
        current = (current[key] as { items: { properties: Record<string, unknown> } }).items.properties;
      } else {
        current[key] ??= { type: "object", additionalProperties: false, properties: {} };
        current = (current[key] as { properties: Record<string, unknown> }).properties;
      }
    }
    current[parts[parts.length - 1]] = metricJsonSchema;
  }

  return result;
}

function metricsToNested(): Record<string, unknown> {
  const result: Record<string, unknown> = {};
  const allMetrics: IReadonlyMetric[] = [
    ...MetricSource.variableMetrics,
    ...MetricSource.constantMetrics,
  ];

  for (const m of allMetrics) {
    const parts = m.path.split("/");
    let current = result;
    for (let i = 0; i < parts.length - 1; i++) {
      const key = parts[i];
      const nextKey = parts[i + 1];
      const isNextIndex = /^\d+$/.test(nextKey);
      current[key] ??= isNextIndex ? [] : {};
      current = current[key] as Record<string, unknown>;
    }
    current[parts[parts.length - 1]] = m.toJson();
  }

  return result;
}

function getStats(host: string) {
  return {
    $schema: `http://${host}/api/v1/stats.schema.json`,
    sampling: {
      intervalSeconds: MetricSource.intervalSeconds,
      lastSampleTime: MetricSource.lastSampleTime?.toISOString() ?? null,
      maxHistorySize: MetricSource.maxHistorySize,
    },
    metrics: metricsToNested(),
  };
}

const fastify = Fastify();

fastify.addHook("onRequest", (_, reply, done) => {
  reply.header("Access-Control-Allow-Origin", "*");
  reply.header("Access-Control-Allow-Methods", "*");
  reply.header("Access-Control-Allow-Headers", "*");
  done();
});

fastify.options("/*", (_, reply) => reply.status(204).send());

fastify.get("/", (_, reply) => reply.redirect("/api", 302));
fastify.get("/api", (_, reply) => reply.redirect("/api/v1", 302));
fastify.get("/api/v1", (_, reply) => reply.redirect("/api/v1/stats.json", 301));

fastify.get("/api/v1/health.json", async () => ({ status: "ok" }));
fastify.get("/api/v1/stats.json", async (req, reply) => {
  reply.header("Cache-Control", "max-age=1");
  return getStats(req.headers.host ?? "localhost");
});
fastify.get("/api/v1/stats.schema.json", async () => {
  const allMetrics: IReadonlyMetric[] = [
    ...MetricSource.variableMetrics,
    ...MetricSource.constantMetrics,
  ];
  const metricsSchema = buildNestedSchema(allMetrics);

  return {
    $schema: "http://json-schema.org/draft-07/schema#",
    type: "object",
    additionalProperties: false,
    required: ["$schema", "sampling", "metrics"],
    properties: {
      $schema: { type: "string", format: "uri" },
      sampling: {
        type: "object",
        additionalProperties: false,
        required: ["intervalSeconds", "lastSampleTime", "maxHistorySize"],
        properties: {
          intervalSeconds: { type: "number" },
          lastSampleTime: { oneOf: [{ type: "null" }, { type: "string", format: "date-time" }] },
          maxHistorySize: { type: "number" },
        },
      },
      metrics: {
        type: "object",
        additionalProperties: false,
        properties: metricsSchema,
      },
    },
  };
});

fastify.listen({ port: PORT, host: "0.0.0.0" }).then((address) => {
  console.log(`Stats server running at ${address}`);
}).catch((err) => {
  console.error(err);
  process.exit(1);
});
