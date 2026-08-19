# solo-pool-go

`solo-pool-go` is a small Bitcoin solo-mining Stratum server written in Go. It obtains block templates from a Bitcoin-compatible `btcd` JSON-RPC endpoint, creates Stratum jobs, serves miners over TCP, and validates submitted shares against both a configured share target and the current network target.

## Current Status

This repository is an early implementation rather than a production-ready mining pool.

- Only the first entry in the `btcd` configuration is used.
- Block templates are refreshed every 10 seconds.
- A valid network-target share is logged as a block candidate; the code does not submit a block through RPC.
- Authentication is accepted by `mining.authorize`, but the worker name and password are not checked against configuration.
- Difficulty is fixed per job. There is no vardiff or difficulty update message despite the Stratum subscription response advertising `mining.set_difficulty`.
- `main.go` calls `parseFlags`, and `config.go` references `LogDebug`, `LogInfo`, and `LogError`; those definitions are not present in the current source tree. Add or restore them before treating the command as runnable.
- The example Bitcoin address is a placeholder and must be replaced with a valid mainnet address.

## How It Works

1. The process loads a JSON configuration and initializes an RPC client.
2. It listens for Stratum TCP connections, defaulting to `0.0.0.0:3333`.
3. A miner subscribes with `mining.subscribe` and receives a random `extranonce1` plus the configured `extranonce2` length.
4. The miner authorizes with `mining.authorize`.
5. The pool calls Bitcoin Core/btcd `getblocktemplate` with SegWit support, constructs a coinbase transaction paying `btcaddress`, computes the transaction Merkle branch, and broadcasts `mining.notify`.
6. The miner submits shares with `mining.submit`. The pool reconstructs the header and double-SHA256 hashes it locally.
7. Shares at or below the configured share target are accepted. Shares at or below the network target are logged as block candidates.

The RPC client uses HTTP JSON-RPC 1.0 with a 15-second request timeout. It supports credentials supplied either in the RPC URL or through the `auth` field.

## Calling Chain

The main runtime starts the TCP accept loop and the block-template refresh loop concurrently. Each miner connection then has a read loop and write loop of its own.

```mermaid
flowchart TD
  A[main] --> B[parseFlags]
  B --> C[NewPool]
  C --> D[NewRpcClient]
  C --> E[Pool.Run]
  E --> F[acceptLoop]
  E --> G[workLoop]

  G --> H[refreshJob]
  H --> I[RpcClient.GetBlockTemplate]
  I --> J[RpcClient.Call getblocktemplate]
  H --> K[buildJob]
  K --> L[Build coinbase and Merkle branch]
  K --> M[Calculate share and network targets]
  K --> N[currentJob.Store]
  N --> O[broadcastNotify]

  F --> P[MinerClient.run]
  P --> Q[writeLoop]
  P --> R[readLoop]
  R --> S[handleRequest]
  S --> T[mining.subscribe]
  T --> O
  S --> U[mining.authorize]
  S --> V[mining.submit]
  V --> W[submitShare]
  W --> X[Rebuild coinbase and header]
  X --> Y[Double SHA-256]
  Y --> Z{Hash meets share target?}
  Z -->|No| AA[Reject share]
  Z -->|Yes| AB[Accept share]
  AB --> AC{Hash meets network target?}
  AC -->|Yes| AD[Log block candidate]
  AC -->|No| AE[Continue mining]
```

## Why Go and Goroutines?

This project uses Go because its workload is primarily concurrent network I/O with short bursts of CPU work: accepting miner connections, reading and writing line-delimited JSON, polling JSON-RPC, and broadcasting new jobs.

### Goroutines Compared with C/C++ Threads Built with Clang

| Concern | Go goroutines | C/C++ threads built with Clang |
| --- | --- | --- |
| Concurrency cost | Lightweight goroutines make it practical to use separate execution flows for the pool, each client, and each client writer. | OS threads are capable but generally heavier to create and manage; a thread pool or event loop is often needed at larger connection counts. |
| Scheduling | The Go runtime multiplexes goroutines over operating-system threads and uses blocking network operations efficiently. | The application must choose and implement `pthread`, C++ thread, an async runtime, or an event loop design. |
| Synchronization | Channels, `sync.Map`, atomics, and `context.Context` provide standard building blocks used directly by this code. | Mutexes, condition variables, atomics, and ownership conventions provide more low-level control but require more lifecycle and race management. |
| Memory safety | Garbage collection and bounds checks remove many use-after-free and buffer-lifetime risks. | C/C++ can avoid garbage-collection overhead, but memory ownership and thread safety must be enforced manually or through libraries and coding standards. |
| CPU performance | Go is fast enough for this server’s control plane, but its runtime and garbage collector add some overhead. | C/C++ can provide tighter control over allocation, CPU affinity, vectorization, and hot hashing loops. |
| Development speed | The standard library has strong support for TCP, HTTP, JSON, logging, and cancellation, keeping the implementation compact. | C/C++ can match these capabilities, but usually requires more explicit resource management and additional libraries. |

For this pool, goroutines are a good fit because most goroutines spend their time waiting for sockets, timers, or RPC responses. The miner performs the high-volume nonce search; the pool mainly assembles jobs, handles submissions, and verifies occasional shares. Using C/C++ threads would not automatically increase mining performance, and using Clang would not change the Stratum or Bitcoin protocol behavior.

Native C/C++ threading may be preferable when the pool itself becomes CPU-bound, needs strict latency or allocation control, integrates with existing native mining code, or must maximize performance on a constrained system. That choice should be based on profiling and benchmarks rather than the number of configured threads. Go can also use multiple CPU cores; its runtime schedules goroutines across operating-system threads according to `GOMAXPROCS`.

## Requirements

- Go 1.24 or newer
- A reachable Bitcoin mainnet node exposing `getblocktemplate` over JSON-RPC
- A valid Bitcoin mainnet payout address
- A Bitcoin miner that supports the Stratum mining protocol

The node must be configured to permit the RPC client to call `getblocktemplate`, including the `segwit` rule requested by the pool.

## Configuration

Configuration is JSON. Start with [`solo-pool.conf.example`](solo-pool.conf.example), but replace its placeholder address and credentials.

```json
{
  "btcaddress": "bc1qyour-valid-mainnet-address",
  "btcd": [
    {
      "url": "127.0.0.1:8332",
      "auth": "rpc-user:rpc-password",
      "notify": false
    }
  ],
  "listen_address": "0.0.0.0:3333",
  "mindiff": 1,
  "startdiff": 42,
  "nonce1length": 4,
  "nonce2length": 8,
  "btcsig": "solo-pool-go",
  "logfile": "solo-pool-go.log",
  "loglevel": 2,
  "console_logger": true
}
```

The fields currently relevant to the running pool are:

| Field | Purpose | Default |
| --- | --- | --- |
| `btcaddress` | Mainnet address used in the coinbase output | Required |
| `btcd[0].url` | Bitcoin JSON-RPC endpoint | `localhost:8332` during config defaults |
| `btcd[0].auth` | `username:password` RPC credentials | Empty |
| `btcd[0].pass` | Password alternative used with `auth` | Empty |
| `listen_address` | Stratum listen address | `0.0.0.0:3333` |
| `startdiff` | Multiplier used to derive the share target from network target | `42` |
| `mindiff` | Minimum difficulty setting retained in config | `1` |
| `nonce1length` | Pool extranonce length in bytes | `4` |
| `nonce2length` | Miner extranonce length in bytes | `8` |
| `btcsig` | Optional coinbase message | `solo-pool-go/<name>` |
| `loglevel` | Log level validated by configuration loading | `2` |
| `console_logger` | Console logging setting retained by configuration loading | `true` |

The configuration type also contains fields for proxy, redirector, upstream, donation, ZMQ, and multi-server modes. Those fields are not used by the current pool execution path.

## Build and Test

From the repository root:

```bash
go test ./...
go build -o solo-pool-go .
```

After restoring the missing flag parser and log-level constants, the intended invocation is expected to be equivalent to:

```bash
./solo-pool-go -config solo-pool.conf
```

The exact flag name is not currently defined in the source, so confirm it when implementing `parseFlags`.

## Connecting a Miner

Configure the miner with:

- Pool URL: the host running this process
- Port: the configured `listen_address` port, normally `3333`
- Username: any worker name, for example `worker-1`
- Password: any value; it is currently accepted but not validated

The miner must complete `mining.subscribe` and `mining.authorize` before submitting shares.

## Project Layout

| File | Responsibility |
| --- | --- |
| `main.go` | Process startup, logging, pool lifecycle |
| `config.go` | JSON configuration, defaults, and validation |
| `rpc.go` | JSON-RPC client and `getblocktemplate` parsing |
| `pool.go` | Job creation, Merkle/header construction, share validation, client management |
| `stratum.go` | Line-delimited JSON Stratum request/response handling |
| `crypto.go` | Hashing, byte order, compact target, and numeric helpers |
| `config_test.go` | Configuration loading and validation test |
| `solo-pool.conf.example` | Example JSON configuration |

## Security and Operations

Do not expose the Stratum port or Bitcoin RPC endpoint directly to the public internet without network controls. RPC credentials are accepted in configuration and should be protected with appropriate file permissions. Because discovered blocks are not submitted by the current implementation, this code should not be used for real solo mining until block submission and the missing startup definitions are implemented and tested.
