package main

import (
    "bytes"
    "context"
    "encoding/binary"
    "encoding/hex"
    "errors"
    "fmt"
    "log"
    "math/big"
    "math/rand"
    "net"
    "sync"
    "sync/atomic"
    "time"

    "github.com/btcsuite/btcd/chaincfg"
    "github.com/btcsuite/btcd/chaincfg/chainhash"
    "github.com/btcsuite/btcd/txscript"
    "github.com/btcsuite/btcd/wire"
    "github.com/btcsuite/btcd/btcutil"
)

type Job struct {
    ID             string
    PrevHash       string
    Coinbase1      string
    Coinbase2      string
    MerkleBranch   []string
    Version        string
    Nbits          string
    Ntime          string
    Clean          bool
    Extranonce1    string
    Extranonce2Len int
    ShareTarget    *big.Int
    NetworkTarget  *big.Int
    HeaderVersion  uint32
    Height         int
}

type Pool struct {
    config        PoolConfig
    rpc           *RpcClient
    logger        *log.Logger
    listener      net.Listener
    clients       sync.Map
    currentJob    atomic.Pointer[Job]
    extranonce1   []byte
    extranonce2Len int
}

type MinerClient struct {
    conn           net.Conn
    send           chan []byte
    pool           *Pool
    subscribed     bool
    authorized     bool
    extranonce1    string
    extranonce2Len int
    closeOnce      sync.Once
}

func NewPool(cfg PoolConfig, logger *log.Logger) (*Pool, error) {
    if cfg.ListenAddress == "" {
        cfg.ListenAddress = "0.0.0.0:3333"
    }
    if cfg.StartDiff == 0 {
        cfg.StartDiff = 42
    }
    if cfg.MinDiff == 0 {
        cfg.MinDiff = 1
    }
    if cfg.Nonce1Length == 0 {
        cfg.Nonce1Length = 4
    }
    if cfg.Nonce2Length == 0 {
        cfg.Nonce2Length = 8
    }

    if len(cfg.BtcDs) == 0 {
        return nil, errors.New("at least one btcd server is required")
    }

    rpcConfig := cfg.BtcDs[0]
    rpcURL := rpcConfig.URL
    rpcAuth := rpcConfig.Auth
    if rpcAuth == "" && rpcConfig.Pass != "" {
        rpcAuth = fmt.Sprintf("%s:%s", rpcConfig.Auth, rpcConfig.Pass)
    }

    rpcClient, err := NewRpcClient(rpcURL, rpcAuth)
    if err != nil {
        return nil, err
    }

    extranonce1, err := randomBytes(cfg.Nonce1Length)
    if err != nil {
        return nil, err
    }

    pool := &Pool{
        config:        cfg,
        rpc:           rpcClient,
        logger:        logger,
        extranonce1:   extranonce1,
        extranonce2Len: cfg.Nonce2Length,
    }
    return pool, nil
}

func (p *Pool) Run(ctx context.Context) error {
    listener, err := net.Listen("tcp", p.config.ListenAddress)
    if err != nil {
        return err
    }
    p.listener = listener
    p.logger.Printf("listening on %s", p.config.ListenAddress)

    errCh := make(chan error, 1)
    go p.acceptLoop(ctx, errCh)
    go p.workLoop(ctx, errCh)

    select {
    case <-ctx.Done():
        p.logger.Println("shutting down")
        return nil
    case err := <-errCh:
        return err
    }
}

func (p *Pool) Close() {
    if p.listener != nil {
        p.listener.Close()
    }
    p.clients.Range(func(key, value interface{}) bool {
        if client, ok := key.(*MinerClient); ok {
            client.close()
        }
        return true
    })
}

func (p *Pool) acceptLoop(ctx context.Context, errCh chan error) {
    for {
        conn, err := p.listener.Accept()
        if err != nil {
            select {
            case <-ctx.Done():
                return
            default:
                errCh <- err
                return
            }
        }

        client := &MinerClient{
            conn:          conn,
            send:          make(chan []byte, 32),
            pool:          p,
            extranonce1:   hex.EncodeToString(p.extranonce1),
            extranonce2Len: p.extranonce2Len,
        }
        p.clients.Store(client, struct{}{})
        go client.run(ctx)
    }
}

func (p *Pool) workLoop(ctx context.Context, errCh chan error) {
    if err := p.refreshJob(); err != nil {
        p.logger.Printf("initial work refresh failed: %v", err)
    }

    ticker := time.NewTicker(10 * time.Second)
    defer ticker.Stop()

    for {
        select {
        case <-ctx.Done():
            return
        case <-ticker.C:
            if err := p.refreshJob(); err != nil {
                p.logger.Printf("refresh work failed: %v", err)
            }
        }
    }
}

func (p *Pool) refreshJob() error {
    template, err := p.rpc.GetBlockTemplate()
    if err != nil {
        return err
    }

    job, err := p.buildJob(template)
    if err != nil {
        return err
    }

    current := p.currentJob.Load()
    if current != nil && current.PrevHash == job.PrevHash && current.Ntime == job.Ntime {
        return nil
    }

    p.currentJob.Store(job)
    p.broadcastNotify(job)
    p.logger.Printf("new job %s height=%d prev=%s", job.ID, job.Height, job.PrevHash)
    return nil
}

func (p *Pool) broadcastNotify(job *Job) {
    p.clients.Range(func(key, value interface{}) bool {
        if client, ok := key.(*MinerClient); ok {
            if client.subscribed {
                client.sendNotify(job)
            }
        }
        return true
    })
}

func (p *Pool) CurrentJob() *Job {
    return p.currentJob.Load()
}

func (p *Pool) buildJob(template *BlockTemplate) (*Job, error) {
    address, err := btcutil.DecodeAddress(p.config.BtcAddress, &chaincfg.MainNetParams)
    if err != nil {
        return nil, err
    }
    pkScript, err := txscript.PayToAddrScript(address)
    if err != nil {
        return nil, err
    }

    placeholder := make([]byte, p.extranonce2Len)
    for i := range placeholder {
        placeholder[i] = byte(0xA5 + i)
    }

    metaScript, err := txscript.NewScriptBuilder().AddInt64(int64(template.Height)).AddData(p.extranonce1).AddData(placeholder).AddData([]byte(p.config.CoinbaseMessage())).Script()
    if err != nil {
        return nil, err
    }

    tx := wire.NewMsgTx(wire.TxVersion)
    tx.AddTxIn(&wire.TxIn{
        PreviousOutPoint: wire.OutPoint{Hash: chainhash.Hash{}, Index: wire.MaxPrevOutIndex},
        SignatureScript:  metaScript,
        Sequence:         wire.MaxTxInSequenceNum,
    })
    tx.AddTxOut(&wire.TxOut{Value: template.CoinbaseValue, PkScript: pkScript})

    var bufTx bytes.Buffer
    if err := tx.Serialize(&bufTx); err != nil {
        return nil, err
    }

    fullCoinbase := bufTx.Bytes()
    index := bytes.Index(fullCoinbase, placeholder)
    if index < 0 {
        return nil, errors.New("unable to split coinbase transaction around extranonce placeholder")
    }

    coinbase1Bytes := fullCoinbase[:index]
    coinbase2Bytes := fullCoinbase[index+len(placeholder):]
    coinbase1Hex := hex.EncodeToString(coinbase1Bytes)
    coinbase2Hex := hex.EncodeToString(coinbase2Bytes)

    coinbaseHash := doubleSha256(fullCoinbase)

    leafHashes := make([][]byte, 0, len(template.Transactions))
    for _, txn := range template.Transactions {
        txnBytes, err := hex.DecodeString(txn.Data)
        if err != nil {
            return nil, err
        }
        leafHashes = append(leafHashes, doubleSha256(txnBytes))
    }

    branch, err := computeMerkleBranch(coinbaseHash, leafHashes)
    if err != nil {
        return nil, err
    }

    nbitsValue, err := parseHexUint32(template.Bits)
    if err != nil {
        return nil, err
    }
    networkTarget := compactToBig(nbitsValue)
    shareTarget := new(big.Int).Mul(networkTarget, big.NewInt(p.config.StartDiff))

    jobID := fmt.Sprintf("%x", rand.Uint64())
    return &Job{
        ID:             jobID,
        PrevHash:       template.PreviousBlockHash,
        Coinbase1:      coinbase1Hex,
        Coinbase2:      coinbase2Hex,
        MerkleBranch:   branch,
        Version:        fmt.Sprintf("%08x", uint32(template.Version)),
        Nbits:          template.Bits,
        Ntime:          fmt.Sprintf("%08x", uint32(template.CurTime)),
        Clean:          true,
        Extranonce1:    hex.EncodeToString(p.extranonce1),
        Extranonce2Len: p.extranonce2Len,
        ShareTarget:    shareTarget,
        NetworkTarget:  networkTarget,
        HeaderVersion:  uint32(template.Version),
        Height:         template.Height,
    }, nil
}

func computeMerkleBranch(coinbaseHash []byte, txHashes [][]byte) ([]string, error) {
    hashes := make([][]byte, len(txHashes)+1)
    hashes[0] = coinbaseHash
    copy(hashes[1:], txHashes)

    branch := make([]string, 0, 16)
    for len(hashes) > 1 {
        if len(hashes)%2 == 1 {
            hashes = append(hashes, hashes[len(hashes)-1])
        }

        next := make([][]byte, len(hashes)/2)
        for i := 0; i < len(hashes); i += 2 {
            left := hashes[i]
            right := hashes[i+1]
            if i == 0 {
                branch = append(branch, hex.EncodeToString(reverseBytes(right)))
            }
            nextHash := doubleSha256(append(left, right...))
            next[i/2] = nextHash
        }
        hashes = next
    }
    return branch, nil
}

func (p *Pool) submitShare(job *Job, extranonce2Hex string, ntimeHex string, nonceHex string) (bool, bool, error) {
    extranonce2, err := hex.DecodeString(extranonce2Hex)
    if err != nil {
        return false, false, err
    }
    if len(extranonce2) != job.Extranonce2Len {
        return false, false, errors.New("invalid extranonce2 length")
    }

    nonce, err := hex.DecodeString(nonceHex)
    if err != nil {
        return false, false, err
    }
    if len(nonce) != 4 {
        return false, false, errors.New("nonce must be 4 bytes")
    }

    ntime, err := hex.DecodeString(ntimeHex)
    if err != nil {
        return false, false, err
    }
    if len(ntime) != 4 {
        return false, false, errors.New("ntime must be 4 bytes")
    }

    coinbase1, err := hex.DecodeString(job.Coinbase1)
    if err != nil {
        return false, false, err
    }
    coinbase2, err := hex.DecodeString(job.Coinbase2)
    if err != nil {
        return false, false, err
    }

    coinbase := append(append(coinbase1, extranonce2...), coinbase2...)
    coinbaseHash := doubleSha256(coinbase)

    root, err := calculateMerkleRoot(coinbaseHash, job.MerkleBranch)
    if err != nil {
        return false, false, err
    }

    prevHashBytes, err := hex.DecodeString(job.PrevHash)
    if err != nil {
        return false, false, err
    }
    if len(prevHashBytes) != 32 {
        return false, false, errors.New("invalid previous hash length")
    }

    header := make([]byte, 80)
    binary.LittleEndian.PutUint32(header[0:4], job.HeaderVersion)
    copy(header[4:36], reverseBytes(prevHashBytes))
    copy(header[36:68], reverseBytes(root))
    copy(header[68:72], reverseBytes(ntime))

    bitsBytes, err := hex.DecodeString(job.Nbits)
    if err != nil {
        return false, false, err
    }
    if len(bitsBytes) != 4 {
        return false, false, errors.New("invalid nbits length")
    }
    copy(header[72:76], reverseBytes(bitsBytes))
    copy(header[76:80], reverseBytes(nonce))

    hash := doubleSha256(header)
    hashInt := bytesToBig(reverseBytes(hash))

    accepted := hashInt.Cmp(job.ShareTarget) <= 0
    blockFound := hashInt.Cmp(job.NetworkTarget) <= 0
    return accepted, blockFound, nil
}

func calculateMerkleRoot(coinbaseHash []byte, branch []string) ([]byte, error) {
    root := coinbaseHash
    for _, hexHash := range branch {
        sibling, err := hex.DecodeString(hexHash)
        if err != nil {
            return nil, err
        }
        if len(sibling) != 32 {
            return nil, errors.New("invalid merkle branch hash length")
        }
        siblingLE := reverseBytes(sibling)
        root = doubleSha256(append(root, siblingLE...))
    }
    return root, nil
}
