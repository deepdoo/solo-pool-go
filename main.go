package main

import (
    "context"
    "flag"
    "fmt"
    "log"
    "os"
)

func main() {
    cfg, err := parseFlags()
    if err != nil {
        fmt.Fprintf(os.Stderr, "%v\n", err)
        os.Exit(1)
    }

    logger := log.New(os.Stderr, "", log.LstdFlags)
    if cfg.Quiet {
        logger.SetOutput(os.DevNull)
    }

    pool, err := NewPool(cfg, logger)
    if err != nil {
        fmt.Fprintf(os.Stderr, "failed to initialize pool-go: %v\n", err)
        os.Exit(1)
    }
    defer pool.Close()

    logger.Printf("starting %s", pool.config.Name)
    ctx, cancel := context.WithCancel(context.Background())
    defer cancel()

    if err := pool.Run(ctx); err != nil {
        logger.Fatalf("runtime error: %v", err)
    }
}
