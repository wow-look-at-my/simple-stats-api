package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"syscall"
	"time"

	"stats-api/internal/api"
	"stats-api/internal/metrics"
	"stats-api/internal/sources"
)

const defaultPort = "3847"

func main() {
	port := envOr("PORT", defaultPort)
	procPath := envOr("HOST_PROC", "/proc")

	mountPath := os.Getenv("DISK_PATH")
	if mountPath == "" {
		mountPath = "/host/mnt/user"
		if _, err := os.Stat(mountPath); os.IsNotExist(err) {
			mountPath = "/mnt/user"
		}
	}

	cfg := metrics.Config{
		Interval:    durationEnv("SAMPLE_INTERVAL", time.Second),
		HistorySize: intEnv("HISTORY_SIZE", metrics.DefaultHistorySize),
	}
	reg := metrics.NewRegistry(cfg)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	manager := sources.NewManager(reg)
	manager.Register(sources.NewCPUSource(reg, procPath, runtime.NumCPU()))
	manager.Register(sources.NewRAMSource(reg, procPath))
	manager.Register(sources.NewDiskSource(reg, procPath, mountPath))
	manager.Register(sources.NewNetworkSource(reg, procPath))
	manager.Register(sources.NewSystemSource(reg, procPath))
	manager.Register(sources.NewSelfSource(reg))

	gpuCleanup, gpuProcs, _ := sources.InitGPUSources(reg, manager)
	defer gpuCleanup()

	// Per-container metrics need the daemon socket. Without it the whole
	// containers category is absent, the honest shape for "not measurable
	// here", and the log says why.
	socket := envOr("DOCKER_SOCKET", sources.DefaultDockerSocket)
	if containers, err := sources.NewContainersSource(reg, socket, runtime.NumCPU(), gpuProcs); err != nil {
		log.Printf("Container metrics disabled: %v", err)
	} else {
		manager.Register(containers)
	}

	go manager.Run(ctx)

	server := &http.Server{
		Addr:         ":" + port,
		Handler:      api.NewRouter(reg),
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
	}

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigChan
		log.Println("Shutting down...")
		cancel()

		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutdownCancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			log.Printf("HTTP shutdown error: %v", err)
		}
	}()

	log.Printf("Stats server running at http://0.0.0.0:%s (interval=%s, history=%d)", port, cfg.Interval, cfg.HistorySize)
	if err := server.ListenAndServe(); err != http.ErrServerClosed {
		log.Fatalf("HTTP server error: %v", err)
	}

	if err := manager.Close(); err != nil {
		log.Printf("Manager close error: %v", err)
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// intEnv reads a positive integer. A set-but-unusable value is a typo in the
// deployment, not a request for the default, so it stops startup.
func intEnv(key string, fallback int) int {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v <= 0 {
		log.Fatalf("%s must be a positive integer, got %q", key, raw)
	}
	return v
}

// durationEnv reads a positive number of seconds (integer or fractional).
func durationEnv(key string, fallback time.Duration) time.Duration {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || v <= 0 {
		log.Fatalf("%s must be a positive number of seconds, got %q", key, raw)
	}
	return time.Duration(v * float64(time.Second))
}
