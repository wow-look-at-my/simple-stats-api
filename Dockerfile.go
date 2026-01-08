# Build stage with CGO for NVML
FROM golang:1.22 AS builder

WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=1 go build -ldflags="-s -w" -o /stats-api ./cmd/stats-api

# Runtime stage - need glibc for NVML
FROM debian:bookworm-slim

WORKDIR /app
COPY --from=builder /stats-api /app/stats-api

EXPOSE 3847
CMD ["/app/stats-api"]
