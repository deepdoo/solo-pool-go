package main

import (
    "crypto/rand"
    "crypto/sha256"
    "encoding/binary"
    "encoding/hex"
    "math/big"
)

func randomBytes(length int) ([]byte, error) {
    if length <= 0 {
        return nil, nil
    }
    out := make([]byte, length)
    if _, err := rand.Read(out); err != nil {
        return nil, err
    }
    return out, nil
}

func doubleSha256(data []byte) []byte {
    first := sha256.Sum256(data)
    second := sha256.Sum256(first[:])
    return second[:]
}

func reverseBytes(data []byte) []byte {
    out := make([]byte, len(data))
    for i := range data {
        out[i] = data[len(data)-1-i]
    }
    return out
}

func compactToBig(compact uint32) *big.Int {
    exponent := uint(compact >> 24)
    mantissa := compact & 0x007fffff
    bn := new(big.Int).SetUint64(uint64(mantissa))

    if exponent <= 3 {
        shift := 8 * (3 - exponent)
        bn.Rsh(bn, shift)
    } else {
        shift := 8 * (exponent - 3)
        bn.Lsh(bn, shift)
    }
    return bn
}

func parseHexUint32(hexString string) (uint32, error) {
    data, err := hex.DecodeString(hexString)
    if err != nil {
        return 0, err
    }
    if len(data) != 4 {
        return 0, err
    }
    return binary.BigEndian.Uint32(data), nil
}

func bytesToBig(val []byte) *big.Int {
    return new(big.Int).SetBytes(val)
}
