package main

import (
	"flag"
	"fmt"
	"log/slog"
	"os"
)

func main() {
	configPath := flag.String("config", "sentinel-config.yaml", "path to sentinel config file")
	flag.Parse()

	slog.Info("vigil-sentinel starting", "config", *configPath)

	// Placeholder: sentinel will be implemented in Phase 4
	fmt.Fprintf(os.Stderr, "vigil-sentinel is a placeholder. Full implementation in Phase 4.\n")
	fmt.Fprintf(os.Stderr, "Config: %s\n", *configPath)

	slog.Info("vigil-sentinel: placeholder binary, exiting")
}
