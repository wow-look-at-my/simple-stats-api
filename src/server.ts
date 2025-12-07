import Fastify from "fastify";
import "./metric_sources/index.js";
import { MetricSource, IReadonlyMetric } from "./metrics/index.js";

const PORT = 3847;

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

fastify.get("/", (_, reply) => reply.redirect("/api", 302));
fastify.get("/api", (_, reply) => reply.redirect("/api/v1", 302));
fastify.get("/api/v1", (_, reply) => reply.redirect("/api/v1/stats.json", 301));

fastify.get("/api/v1/health.json", async () => ({ status: "ok" }));
fastify.get("/api/v1/stats.json", async (req, reply) => {
  reply.header("Cache-Control", "max-age=1");
  return getStats(req.headers.host ?? "localhost");
});
fastify.get("/api/v1/stats.schema.json", async () => ({ $schema: "http://json-schema.org/draft-07/schema#", type: "object" }));

fastify.listen({ port: PORT, host: "0.0.0.0" }).then((address) => {
  console.log(`Stats server running at ${address}`);
}).catch((err) => {
  console.error(err);
  process.exit(1);
});
