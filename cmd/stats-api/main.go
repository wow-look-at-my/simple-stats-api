package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"stats-api/internal/api"
	"stats-api/internal/sources"
)

const defaultPort = "3847"

func main() {
	// Configuration
	port := os.Getenv("PORT")
	if port == "" {
		port = defaultPort
	}

	procPath := os.Getenv("HOST_PROC")
	if procPath == "" {
		procPath = "/proc"
	}

	mountPath := "/host/mnt/user"
	if _, err := os.Stat(mountPath); os.IsNotExist(err) {
		mountPath = "/mnt/user"
	}

	// Create context for graceful shutdown
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Initialize source manager
	manager := sources.NewManager()

	// Register all sources
	manager.Register(sources.NewCPUSource(procPath, runtime.NumCPU()))
	manager.Register(sources.NewRAMSource(procPath))
	manager.Register(sources.NewDiskSource(procPath, mountPath))
	manager.Register(sources.NewSelfSource())

	// Initialize GPU sources (optional, may fail)
	gpuCleanup, _ := sources.InitGPUSources(manager)
	defer gpuCleanup()

	// Start metric collection in background
	go manager.Run(ctx)

	// Create HTTP server
	server := &http.Server{
		Addr:         ":" + port,
		Handler:      api.NewRouter(),
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
	}

	// Handle shutdown signals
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

	// Start server
	log.Printf("Stats server running at http://0.0.0.0:%s", port)
	if err := server.ListenAndServe(); err != http.ErrServerClosed {
		log.Fatalf("HTTP server error: %v", err)
	}

	// Cleanup
	if err := manager.Close(); err != nil {
		log.Printf("Manager close error: %v", err)
	}
}
