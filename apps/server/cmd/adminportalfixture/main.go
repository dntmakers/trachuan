package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"danny.vn/trachuan/apps/server/cmd/adminportalfixture/internal/fixture"
)

func main() {
	var cfg fixture.Config
	flag.StringVar(&cfg.Listen, "listen", "127.0.0.1:0", "bridge address")
	flag.StringVar(&cfg.Control, "control", "127.0.0.1:0", "control address")
	flag.StringVar(&cfg.StateDir, "state-dir", "", "private state directory")
	flag.StringVar(&cfg.DatabaseURL, "database-url", "", "test database URL")
	flag.Parse()
	if flag.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "unexpected arguments")
		os.Exit(2)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := fixture.Run(ctx, cfg, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "fixture failed:", err)
		os.Exit(1)
	}
}
