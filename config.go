package main

import (
    "encoding/json"
    "errors"
    "fmt"
    "os"
    "path/filepath"
    "strings"
)

type StringArray []string

type HexUint32 uint32

type BTCD struct {
    URL    string `json:"url"`
    Auth   string `json:"auth"`
    Pass   string `json:"pass"`
    Notify bool   `json:"notify"`
}

type ProxyConfig struct {
    URL  string `json:"url"`
    Auth string `json:"auth"`
    Pass string `json:"pass"`
}

type PoolConfig struct {
    ConfigPath   string        `json:"-"`
    Name         string        `json:"-"`
    SocketDir    string        `json:"-"`
    GroupName    string        `json:"-"`
    KillOld      bool          `json:"-"`
    HandOver     bool          `json:"-"`
    Daemon       bool          `json:"-"`
    Quiet        bool          `json:"-"`
    LogShares    bool          `json:"-"`
    BtcSolo      bool          `json:"-"`
    ProxyMode    bool          `json:"-"`
    Passthrough  bool          `json:"-"`
    Redirector   bool          `json:"-"`
    Remote       bool          `json:"-"`
    Userproxy    bool          `json:"-"`
    ModeOnly     bool          `json:"-"`
    LogFilename  string        `json:"logfile"`
    LogLevel     int           `json:"loglevel"`
    ConsoleLogger bool         `json:"console_logger"`
    ListenAddress string       `json:"listen_address"`
    BtcDs        []BTCD        `json:"btcd"`
    BtcAddress   string        `json:"btcaddress"`
    BtcSig       string        `json:"btcsig"`
    BlockPoll    int           `json:"blockpoll"`
    Nonce1Length int           `json:"nonce1length"`
    Nonce2Length int           `json:"nonce2length"`
    UpdateInterval int         `json:"update_interval"`
    VersionMask  HexUint32     `json:"version_mask"`
    DropIdle     int           `json:"dropidle"`
    ServerURLs   StringArray   `json:"serverurl"`
    NodeServers  StringArray   `json:"nodeserver"`
    Trusted      StringArray   `json:"trusted"`
    Upstream     string        `json:"upstream"`
    MinDiff      int64         `json:"mindiff"`
    StartDiff    int64         `json:"startdiff"`
    HighDiff     int64         `json:"highdiff"`
    MaxDiff      int64         `json:"maxdiff"`
    LogDir       string        `json:"logdir"`
    MaxClients   int           `json:"maxclients"`
    Donation     float64       `json:"donation"`
    Proxies      []ProxyConfig `json:"proxy"`
    RedirectURLs StringArray   `json:"redirecturl"`
    ZmqBlock     string        `json:"zmqblock"`
}

func (a *StringArray) UnmarshalJSON(data []byte) error {
    if len(data) == 0 || string(data) == "null" {
        *a = nil
        return nil
    }
    if data[0] == '"' {
        var single string
        if err := json.Unmarshal(data, &single); err != nil {
            return err
        }
        *a = StringArray{single}
        return nil
    }
    var values []string
    if err := json.Unmarshal(data, &values); err != nil {
        return err
    }
    *a = StringArray(values)
    return nil
}

func (h *HexUint32) UnmarshalJSON(data []byte) error {
    if len(data) == 0 || string(data) == "null" {
        *h = 0
        return nil
    }
    if data[0] == '"' {
        var str string
        if err := json.Unmarshal(data, &str); err != nil {
            return err
        }
        str = strings.TrimPrefix(str, "0x")
        if str == "" {
            *h = 0
            return nil
        }
        var value uint32
        _, err := fmt.Sscanf(str, "%x", &value)
        if err != nil {
            return err
        }
        *h = HexUint32(value)
        return nil
    }
    var value uint32
    if err := json.Unmarshal(data, &value); err != nil {
        return err
    }
    *h = HexUint32(value)
    return nil
}

func (c *PoolConfig) defaultInstanceName() string {
    switch {
    case c.NodeServers != nil && len(c.NodeServers) > 0:
        return "node"
    case c.Redirector:
        return "redirector"
    case c.Passthrough:
        return "passthrough"
    case c.ProxyMode:
        return "proxy"
    case c.BtcSolo:
        return "pool"
    default:
        return "pool"
    }
}

func (c *PoolConfig) Mode() string {
    switch {
    case c.Redirector:
        return "redirector"
    case c.Passthrough:
        return "passthrough"
    case c.ProxyMode:
        return "proxy"
    case c.Userproxy:
        return "userproxy"
    case c.Remote:
        return "remote"
    case c.BtcSolo:
        return "btcsolo"
    default:
        return "pool"
    }
}

func (c *PoolConfig) Load() error {
    if c.ConfigPath == "" {
        return errors.New("config path is required")
    }
    file, err := os.Open(c.ConfigPath)
    if err != nil {
        return err
    }
    defer file.Close()

    decoder := json.NewDecoder(file)
    if err := decoder.Decode(c); err != nil {
        return err
    }

    c.applyDefaults()
    return nil
}

func (c *PoolConfig) Validate() error {
    if c.LogLevel < LogDebug || c.LogLevel > LogError {
        return errors.New("invalid log level")
    }
    if c.Donation < 0 {
        return errors.New("donation percentage cannot be negative")
    }
    if c.Donation > 99.9 {
        c.Donation = 99.9
    }
    if c.BtcAddress == "" {
        return errors.New("btcaddress is required in configuration")
    }
    if len(c.BtcDs) == 0 && c.Upstream == "" {
        return errors.New("at least one btcd entry is required")
    }
    return nil
}

func (c *PoolConfig) applyDefaults() {
    if c.LogFilename == "" {
        c.LogFilename = "pool.log"
    }
    if c.LogLevel < LogDebug || c.LogLevel > LogError {
        c.LogLevel = LogInfo
    }
    if c.ConfigPath != "" && c.Name == "" {
        c.Name = strings.TrimSuffix(filepath.Base(c.ConfigPath), filepath.Ext(c.ConfigPath))
    }
    if c.Name == "" {
        c.Name = "pool"
    }
    if c.SocketDir == "" {
        c.SocketDir = filepath.Join(os.TempDir(), c.Name)
    }
    if c.ListenAddress == "" {
        c.ListenAddress = "0.0.0.0:3333"
    }
    if c.VersionMask == 0 {
        c.VersionMask = 0x1fffe000
    }
    if c.Donation < 0.1 {
        c.Donation = 0
    }
    if c.Donation > 99.9 {
        c.Donation = 99.9
    }
    if c.StartDiff == 0 {
        c.StartDiff = 42
    }
    if c.MinDiff == 0 {
        c.MinDiff = 1
    }
    if c.Nonce1Length == 0 {
        c.Nonce1Length = 4
    }
    if c.Nonce2Length == 0 {
        c.Nonce2Length = 8
    }
    if c.ConsoleLogger == false {
        c.ConsoleLogger = true
    }
    if len(c.BtcDs) == 0 {
        c.BtcDs = []BTCD{{URL: "localhost:8332", Auth: "user:pass", Pass: "", Notify: false}}
    }
    if len(c.ServerURLs) == 0 && c.Upstream != "" {
        c.ServerURLs = StringArray{c.Upstream}
    }
}

func (c *PoolConfig) CoinbaseMessage() string {
    if c.BtcSig != "" {
        return c.BtcSig
    }
    return fmt.Sprintf("solo-pool-go/%s", c.Name)
}
