import Fastify from "fastify";
import { getHistory, getLatest, getAverage, getMin, getMax } from "./history.js";

const PORT = 3847;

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
    cpu: {
      type: "object",
      properties: {
        percent: { type: "number" },
      },
    },
    ram: resourceSchema,
    gpu: {
      oneOf: [{ type: "array", items: resourceSchema }, { type: "null" }],
    },
    disk: resourceSchema,
  },
} as const;

const historyEntrySchema = {
  type: "object",
  properties: {
    ...statsSchema.properties,
    timestamp: { type: "number" },
  },
} as const;

const historySchema = {
  type: "array",
  items: historyEntrySchema,
} as const;

const fastify = Fastify();

function jsonEndpoint<T>(
  path: string,
  schema: object,
  handler: () => T | Promise<T>,
) {
  fastify.get(`${path}.json`, { schema: { response: { 200: schema } } }, handler);
  fastify.get(`${path}.schema.json`, async () => schema);
}

jsonEndpoint("/api/v1/health", { type: "object", properties: { status: { type: "string" } } }, () => ({ status: "ok" }));
jsonEndpoint("/api/v1/history", historySchema, getHistory);
jsonEndpoint("/api/v1/average", statsSchema, () => getAverage() ?? { error: "No data yet" });
jsonEndpoint("/api/v1/min", statsSchema, () => getMin() ?? { error: "No data yet" });
jsonEndpoint("/api/v1/max", statsSchema, () => getMax() ?? { error: "No data yet" });

fastify.get("/api/v1/current.json", {
  schema: {
    response: {
      200: statsSchema,
      503: { type: "object", properties: { error: { type: "string" } } },
    },
  },
}, async (_request, reply) => {
  const latest = getLatest();
  if (!latest) {
    reply.code(503);
    return { error: "No data yet" };
  }
  return latest;
});
fastify.get("/api/v1/current.schema.json", async () => statsSchema);

fastify.listen({ port: PORT, host: "0.0.0.0" }).then((address) => {
  console.log(`Stats server running at ${address}`);
}).catch((err) => {
  console.error(err);
  process.exit(1);
});
