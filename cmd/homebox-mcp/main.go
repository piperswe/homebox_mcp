package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/piperswe/homebox_mcp/internal/config"
	"github.com/piperswe/homebox_mcp/internal/mcpserver"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "homebox-mcp: fatal error: %v\n", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := mcpserver.Run(ctx, cfg); err != nil {
		fmt.Fprintf(os.Stderr, "homebox-mcp: fatal error: %v\n", err)
		os.Exit(1)
	}
}
