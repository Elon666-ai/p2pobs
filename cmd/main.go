package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"multi-obs-launcher/internal/launcher"
	"multi-obs-launcher/internal/tracer"
)

func main() {
	manifestPath := flag.String("manifest", "../../config/manifest.json", "path to manifest.json")
	logDir := flag.String("logdir", "logs", "directory to place logs")
	statusPort := flag.Int("status-port", 0, "optional HTTP status port (0 to disable)")
	flag.Parse()

	if err := os.MkdirAll(*logDir, 0o755); err != nil {
		log.Fatalf("failed to create logdir: %v", err)
	}

	// load manifest
	data, err := os.ReadFile(*manifestPath)
	if err != nil {
		log.Fatalf("failed to read manifest: %v", err)
	}
	var m launcher.Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		log.Fatalf("failed to parse manifest: %v", err)
	}

	// prepare launcher
	l := launcher.NewLauncher(&m, *logDir)

	// optional HTTP status server
	if *statusPort > 0 {
		go func() {
			if err := l.StartStatusServer(*statusPort); err != nil {
				log.Printf("status server error: %v", err)
			}
		}()
	}

	// start streams
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := l.StartAll(ctx); err != nil {
		log.Fatalf("failed to start workers: %v", err)
	}

	// wait for interrupt (Ctrl+C)
	// done := make(chan os.Signal, 1)
	// Use a simple blocking wait loop here instead of signal package for cross-platform sample.
	fmt.Println("multi-obs-launcher running. press 'q' then Enter to quit.")

	reader := bufio.NewReader(os.Stdin)
	for {
		input, _ := reader.ReadString('\n')
		input = strings.TrimSpace(input)
		if input == "q" || input == "Q" {
			fmt.Println("quit signal received.")
			break
		}
	}

	defer func() {
		defer tracer.TryException()

		log.Println("graceful shutting down...")
		// graceful stop
		l.StopAll()
		// give children time to exit
		time.Sleep(2 * time.Second)
	}()

}
