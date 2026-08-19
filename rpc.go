package main

import (
    "bytes"
    "encoding/json"
    "errors"
    "fmt"
    "io"
    "net/http"
    "net/url"
    "strings"
    "time"
)

type RpcClient struct {
    endpoint string
    username string
    password string
    client   *http.Client
}

type rpcRequest struct {
    Jsonrpc string      `json:"jsonrpc"`
    ID      string      `json:"id"`
    Method  string      `json:"method"`
    Params  interface{} `json:"params"`
}

type rpcResponse struct {
    Result json.RawMessage `json:"result"
    Error  *rpcError      `json:"error"`
    ID     string         `json:"id"`
}

type rpcError struct {
    Code    int    `json:"code"`
    Message string `json:"message"`
}

type BlockTemplate struct {
    PreviousBlockHash string          `json:"previousblockhash"`
    Version           int32           `json:"version"`
    Bits              string          `json:"bits"`
    CurTime           int64           `json:"curtime"`
    Height            int             `json:"height"`
    CoinbaseValue     int64           `json:"coinbasevalue"`
    Transactions      []gbtTransaction `json:"transactions"`
    Rules             []string        `json:"rules"`
}

type gbtTransaction struct {
    Data    string `json:"data"`
    Hash    string `json:"hash"`
    Depends []int  `json:"depends"`
    Fee     int64  `json:"fee"`
}

func NewRpcClient(endpoint string, auth string) (*RpcClient, error) {
    if !strings.Contains(endpoint, "://") {
        endpoint = "http://" + endpoint
    }
    parsed, err := url.Parse(endpoint)
    if err != nil {
        return nil, err
    }
    if parsed.Scheme != "http" && parsed.Scheme != "https" {
        return nil, fmt.Errorf("unsupported rpc scheme %s", parsed.Scheme)
    }

    username, password := "", ""
    if parsed.User != nil {
        username = parsed.User.Username()
        password, _ = parsed.User.Password()
        parsed.User = nil
    }
    if auth != "" {
        if username != "" {
            return nil, errors.New("rpc auth provided in both URL and configuration")
        }
        parts := strings.SplitN(auth, ":", 2)
        username = parts[0]
        if len(parts) == 2 {
            password = parts[1]
        }
    }

    return &RpcClient{
        endpoint: parsed.String(),
        username: username,
        password: password,
        client: &http.Client{
            Timeout: 15 * time.Second,
        },
    }, nil
}

func (r *RpcClient) Call(method string, params interface{}) (json.RawMessage, error) {
    body, err := json.Marshal(rpcRequest{
        Jsonrpc: "1.0",
        ID:      "maneki-neko",
        Method:  method,
        Params:  params,
    })
    if err != nil {
        return nil, err
    }

    req, err := http.NewRequest(http.MethodPost, r.endpoint, bytes.NewReader(body))
    if err != nil {
        return nil, err
    }
    req.Header.Set("Content-Type", "application/json")
    if r.username != "" {
        req.SetBasicAuth(r.username, r.password)
    }

    resp, err := r.client.Do(req)
    if err != nil {
        return nil, err
    }
    defer resp.Body.Close()

    data, err := io.ReadAll(resp.Body)
    if err != nil {
        return nil, err
    }

    if resp.StatusCode < 200 || resp.StatusCode >= 300 {
        return nil, fmt.Errorf("rpc request failed: %s", string(data))
    }

    var rpcResp rpcResponse
    if err := json.Unmarshal(data, &rpcResp); err != nil {
        return nil, err
    }
    if rpcResp.Error != nil {
        return nil, fmt.Errorf("rpc error %d: %s", rpcResp.Error.Code, rpcResp.Error.Message)
    }
    return rpcResp.Result, nil
}

func (r *RpcClient) GetBlockTemplate() (*BlockTemplate, error) {
    params := []interface{}{map[string]interface{}{
        "capabilities": []string{"coinbasetxn", "workid", "coinbase/append"},
        "rules":        []string{"segwit"},
    }}
    raw, err := r.Call("getblocktemplate", params)
    if err != nil {
        return nil, err
    }

    var template BlockTemplate
    if err := json.Unmarshal(raw, &template); err != nil {
        return nil, err
    }
    return &template, nil
}
