package main

import (
    "bufio"
    "bytes"
    "context"
    "encoding/json"
    "fmt"
    "io"
    "net"
)

type stratumRequest struct {
    ID     interface{}       `json:"id"`
    Method string            `json:"method"`
    Params []json.RawMessage `json:"params"`
}

type stratumResponse struct {
    ID     interface{} `json:"id"`
    Result interface{} `json:"result"
    Error  interface{} `json:"error"
}

type stratumError struct {
    Code    int    `json:"code"`
    Message string `json:"message"`
}

func (c *MinerClient) run(ctx context.Context) {
    defer c.close()
    go c.writeLoop()
    c.readLoop(ctx)
}

func (c *MinerClient) readLoop(ctx context.Context) {
    reader := bufio.NewReader(c.conn)
    for {
        line, err := reader.ReadBytes('\n')
        if err != nil {
            if err != io.EOF {
                c.pool.logger.Printf("miner read error: %v", err)
            }
            return
        }
        if len(bytes.TrimSpace(line)) == 0 {
            continue
        }

        var req stratumRequest
        if err := json.Unmarshal(bytes.TrimSpace(line), &req); err != nil {
            c.sendError(nil, -32700, "parse error")
            continue
        }
        c.handleRequest(&req)
    }
}

func (c *MinerClient) writeLoop() {
    for msg := range c.send {
        _, err := c.conn.Write(append(msg, '\n'))
        if err != nil {
            c.pool.logger.Printf("miner write error: %v", err)
            return
        }
    }
}

func (c *MinerClient) handleRequest(req *stratumRequest) {
    switch req.Method {
    case "mining.subscribe":
        c.handleSubscribe(req)
    case "mining.authorize":
        c.handleAuthorize(req)
    case "mining.submit":
        c.handleSubmit(req)
    default:
        c.sendError(req.ID, -32601, "Method not found")
    }
}

func (c *MinerClient) handleSubscribe(req *stratumRequest) {
    c.subscribed = true
    result := []interface{}{
        []interface{}{[]interface{}{"mining.set_difficulty", ""}},
        c.extranonce1,
        c.extranonce2Len,
    }
    c.sendResponse(req.ID, result)

    if job := c.pool.CurrentJob(); job != nil {
        c.sendNotify(job)
    }
}

func (c *MinerClient) handleAuthorize(req *stratumRequest) {
    if len(req.Params) < 2 {
        c.sendError(req.ID, -32602, "Invalid authorize parameters")
        return
    }
    var worker, password string
    if err := json.Unmarshal(req.Params[0], &worker); err != nil {
        c.sendError(req.ID, -32602, "Invalid worker")
        return
    }
    if err := json.Unmarshal(req.Params[1], &password); err != nil {
        c.sendError(req.ID, -32602, "Invalid password")
        return
    }
    c.authorized = true
    c.sendResponse(req.ID, true)
    c.pool.logger.Printf("miner authorized %s", worker)
}

func (c *MinerClient) handleSubmit(req *stratumRequest) {
    if !c.authorized {
        c.sendError(req.ID, 24, "unauthorized")
        return
    }
    if len(req.Params) < 5 {
        c.sendError(req.ID, -32602, "Invalid submit parameters")
        return
    }

    var worker string
    var jobID string
    var extranonce2 string
    var ntime string
    var nonce string

    if err := json.Unmarshal(req.Params[0], &worker); err != nil {
        c.sendError(req.ID, -32602, "Invalid worker")
        return
    }
    if err := json.Unmarshal(req.Params[1], &jobID); err != nil {
        c.sendError(req.ID, -32602, "Invalid job id")
        return
    }
    if err := json.Unmarshal(req.Params[2], &extranonce2); err != nil {
        c.sendError(req.ID, -32602, "Invalid extranonce2")
        return
    }
    if err := json.Unmarshal(req.Params[3], &ntime); err != nil {
        c.sendError(req.ID, -32602, "Invalid ntime")
        return
    }
    if err := json.Unmarshal(req.Params[4], &nonce); err != nil {
        c.sendError(req.ID, -32602, "Invalid nonce")
        return
    }

    job := c.pool.CurrentJob()
    if job == nil || job.ID != jobID {
        c.sendError(req.ID, 21, "Job not found")
        return
    }

    accepted, blockFound, err := c.pool.submitShare(job, extranonce2, ntime, nonce)
    if err != nil {
        c.sendError(req.ID, 20, fmt.Sprintf("Share rejected: %v", err))
        return
    }
    if !accepted {
        c.sendError(req.ID, 23, "low difficulty share")
        return
    }
    if blockFound {
        c.pool.logger.Printf("block candidate found by %s on job %s", worker, jobID)
    }
    c.sendResponse(req.ID, true)
}

func (c *MinerClient) sendResponse(id interface{}, result interface{}) {
    response := stratumResponse{ID: id, Result: result, Error: nil}
    c.sendJSON(response)
}

func (c *MinerClient) sendError(id interface{}, code int, message string) {
    response := stratumResponse{ID: id, Result: nil, Error: stratumError{Code: code, Message: message}}
    c.sendJSON(response)
}

func (c *MinerClient) sendJSON(payload interface{}) {
    data, err := json.Marshal(payload)
    if err != nil {
        c.pool.logger.Printf("failed to marshal response: %v", err)
        return
    }
    select {
    case c.send <- data:
    default:
        c.pool.logger.Println("dropping response because send buffer is full")
    }
}

func (c *MinerClient) sendNotify(job *Job) {
    payload := map[string]interface{}{
        "id":     nil,
        "method": "mining.notify",
        "params": []interface{}{
            job.ID,
            job.PrevHash,
            job.Coinbase1,
            job.Coinbase2,
            job.MerkleBranch,
            job.Version,
            job.Nbits,
            job.Ntime,
            job.Clean,
        },
    }
    c.sendJSON(payload)
}

func (c *MinerClient) close() {
    c.closeOnce.Do(func() {
        c.pool.clients.Delete(c)
        close(c.send)
        _ = c.conn.Close()
    })
}
