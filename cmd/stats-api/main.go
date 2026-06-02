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

	gpuCleanup, _ := sources.InitGPUSources(reg, manager)
	defer gpuCleanup()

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

func intEnv(key string, fallback int) int {
	if v, err := strconv.Atoi(os.Getenv(key)); err == nil && v > 0 {
		return v
	}
	return fallback
}

// durationEnv reads a number of seconds (integer or fractional) from the env.
func durationEnv(key string, fallback time.Duration) time.Duration {
	if v, err := strconv.ParseFloat(os.Getenv(key), 64); err == nil && v > 0 {
		return time.Duration(v * float64(time.Second))
	}
	return fallback
}
