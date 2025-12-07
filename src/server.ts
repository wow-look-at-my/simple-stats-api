import Fastify from "fastify";
import { getHistory, getLatest } from "./history.js";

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

const fastify = Fastify();

fastify.get("/api/v1/health.json", {
  schema: {
    response: {
      200: {
        type: "object",
        properties: {
          status: { type: "string" },
        },
      },
    },
  },
}, async () => {
  return { status: "ok" };
});

fastify.get("/api/v1/current.json", {
  schema: {
    response: {
      200: statsSchema,
      503: {
        type: "object",
        properties: {
          error: { type: "string" },
        },
      },
    },
  },
}, async (request, reply) => {
  const latest = getLatest();
  if (!latest) {
    reply.code(503);
    return { error: "No data yet" };
  }
  return latest;
});

fastify.get("/api/v1/history.json", {
  schema: {
    response: {
      200: {
        type: "array",
        items: historyEntrySchema,
      },
    },
  },
}, async () => {
  return getHistory();
});

fastify.listen({ port: PORT, host: "0.0.0.0" }).then((address) => {
  console.log(`Stats server running at ${address}`);
}).catch((err) => {
  console.error(err);
  process.exit(1);
});
