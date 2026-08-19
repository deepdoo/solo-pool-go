package main

import (
    "os"
    "path/filepath"
    "testing"
)

func TestLoadConfig(t *testing.T) {
    configPath := filepath.Join(os.TempDir(), "solo-pool-go-test.json")
    data := []byte(`{
        "btcaddress": "bc1qexampleaddress0000000000000000000000x8d0",
        "btcd": [{"url": "localhost:8332", "auth": "user:pass"}],
        "listen_address": "127.0.0.1:3333",
        "startdiff": 42,
        "nonce1length": 4,
        "nonce2length": 8,
        "loglevel": 2,
        "console_logger": true
    }`)
    if err := os.WriteFile(configPath, data, 0o600); err != nil {
        t.Fatalf("failed to write config: %v", err)
    }
    defer os.Remove(configPath)

    cfg := PoolConfig{ConfigPath: configPath}
    if err := cfg.Load(); err != nil {
        t.Fatalf("Load failed: %v", err)
    }
    if err := cfg.Validate(); err != nil {
        t.Fatalf("Validate failed: %v", err)
    }
    if cfg.ListenAddress != "127.0.0.1:3333" {
        t.Fatalf("expected listen_address set, got %s", cfg.ListenAddress)
    }
    if cfg.StartDiff != 42 {
        t.Fatalf("expected startdiff 42, got %d", cfg.StartDiff)
    }
}
