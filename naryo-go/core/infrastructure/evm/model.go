package evm

import (
	"fmt"
	"math"
	"math/big"

	"github.com/ethereum/go-ethereum/common/hexutil"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/block"
)

// The RPC results below hold only the fields the interactor reads, rather than
// go-ethereum's own types, whose decoding rejects the transaction types and
// header shapes it doesn't know (e.g. those of an L2).

type blockResult struct {
	Number       hexutil.Uint64      `json:"number"`
	Hash         string              `json:"hash"`
	LogsBloom    string              `json:"logsBloom"`
	Size         hexutil.Uint64      `json:"size"`
	GasUsed      hexutil.Uint64      `json:"gasUsed"`
	Timestamp    hexutil.Uint64      `json:"timestamp"`
	Transactions []transactionResult `json:"transactions"`
}

func (r blockResult) toDomain() (*block.EvmBlock, error) {
	transactions := make([]block.EvmTransaction, len(r.Transactions))
	for i, tx := range r.Transactions {
		transaction, err := tx.toDomain()
		if err != nil {
			return nil, err
		}
		transactions[i] = transaction
	}
	return &block.EvmBlock{
		BlockNumber:  uint64(r.Number),
		BlockHash:    r.Hash,
		LogsBloom:    r.LogsBloom,
		Size:         uint64(r.Size),
		GasUsed:      uint64(r.GasUsed),
		Timestamp:    uint64(r.Timestamp),
		Transactions: transactions,
	}, nil
}

// transactionResult is a transaction of a block, or one asked for by hash:
// while the latter is pending, its blockNumber and transactionIndex are null.
type transactionResult struct {
	Hash                 string          `json:"hash"`
	BlockHash            string          `json:"blockHash"`
	BlockNumber          *hexutil.Uint64 `json:"blockNumber"`
	TransactionIndex     *hexutil.Uint64 `json:"transactionIndex"`
	Type                 hexutil.Uint64  `json:"type"`
	ChainID              *hexutil.Big    `json:"chainId"`
	From                 string          `json:"from"`
	To                   *string         `json:"to"`
	Nonce                hexutil.Uint64  `json:"nonce"`
	Gas                  hexutil.Uint64  `json:"gas"`
	GasPrice             *hexutil.Big    `json:"gasPrice"`
	MaxPriorityFeePerGas *hexutil.Big    `json:"maxPriorityFeePerGas"`
	MaxFeePerGas         *hexutil.Big    `json:"maxFeePerGas"`
	Value                *hexutil.Big    `json:"value"`
	Input                string          `json:"input"`
}

func (r transactionResult) toDomain() (block.EvmTransaction, error) {
	if r.Type > math.MaxUint8 {
		return block.EvmTransaction{}, fmt.Errorf("transaction %s: type %d is out of range", r.Hash, uint64(r.Type))
	}
	return block.EvmTransaction{
		Hash:                 r.Hash,
		BlockHash:            r.BlockHash,
		BlockNumber:          valueOrZero(r.BlockNumber),
		TransactionIndex:     valueOrZero(r.TransactionIndex),
		TransactionType:      uint8(r.Type),
		ChainID:              (*big.Int)(r.ChainID),
		From:                 r.From,
		To:                   r.To,
		Nonce:                uint64(r.Nonce),
		Gas:                  uint64(r.Gas),
		GasPrice:             (*big.Int)(r.GasPrice),
		MaxPriorityFeePerGas: (*big.Int)(r.MaxPriorityFeePerGas),
		MaxFeePerGas:         (*big.Int)(r.MaxFeePerGas),
		Value:                (*big.Int)(r.Value),
		Input:                r.Input,
	}, nil
}

func valueOrZero(n *hexutil.Uint64) uint64 {
	if n == nil {
		return 0
	}
	return uint64(*n)
}

type logResult struct {
	Address          string         `json:"address"`
	Topics           []string       `json:"topics"`
	Data             string         `json:"data"`
	BlockNumber      hexutil.Uint64 `json:"blockNumber"`
	BlockHash        string         `json:"blockHash"`
	TransactionHash  string         `json:"transactionHash"`
	TransactionIndex hexutil.Uint64 `json:"transactionIndex"`
	LogIndex         hexutil.Uint64 `json:"logIndex"`
	Removed          bool           `json:"removed"`
}

func toLogs(results []logResult) []block.EvmLog {
	logs := make([]block.EvmLog, len(results))
	for i, r := range results {
		logs[i] = block.EvmLog{
			Address:          r.Address,
			Topics:           r.Topics,
			Data:             r.Data,
			BlockNumber:      uint64(r.BlockNumber),
			BlockHash:        r.BlockHash,
			TransactionHash:  r.TransactionHash,
			TransactionIndex: uint64(r.TransactionIndex),
			Index:            uint64(r.LogIndex),
			Removed:          r.Removed,
		}
	}
	return logs
}

type receiptResult struct {
	TransactionHash string          `json:"transactionHash"`
	BlockHash       string          `json:"blockHash"`
	BlockNumber     hexutil.Uint64  `json:"blockNumber"`
	Status          *hexutil.Uint64 `json:"status"`
	LogsBloom       string          `json:"logsBloom"`
	Logs            []logResult     `json:"logs"`
	RevertReason    *string         `json:"revertReason"`
}

func (r receiptResult) toDomain() *block.EvmReceipt {
	receipt := &block.EvmReceipt{
		TransactionHash: r.TransactionHash,
		BlockHash:       r.BlockHash,
		BlockNumber:     uint64(r.BlockNumber),
		Status:          (*uint64)(r.Status),
		LogsBloom:       r.LogsBloom,
		Logs:            toLogs(r.Logs),
	}
	if r.RevertReason != nil {
		receipt.RevertReason = decodeRevertReason(*r.RevertReason)
	}
	return receipt
}
