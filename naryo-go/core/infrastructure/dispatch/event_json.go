package eventcodec

import (
	"fmt"
	"math/big"
	"time"

	"github.com/google/uuid"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/common"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/event"
)

// The JSON names match the Go field names the events were stored with before
// the codec existed, ignoring case (encoding/json matches keys that way), so
// events already in the outbox still decode.

type slotEventJSON struct {
	NodeID     uuid.UUID `json:"nodeId"`
	Slot       uint64    `json:"slot"`
	ReceivedAt time.Time `json:"receivedAt"`
}

func fromSlotEvent(e event.SlotEvent) slotEventJSON {
	return slotEventJSON{NodeID: e.NodeID(), Slot: e.Slot(), ReceivedAt: e.ReceivedAt()}
}

func (j slotEventJSON) toDomain() (event.Event, error) {
	return event.NewSlotEvent(j.NodeID, j.Slot, j.ReceivedAt)
}

type blockEventJSON struct {
	NodeID       uuid.UUID         `json:"nodeId"`
	Slot         uint64            `json:"slot"`
	Blockhash    string            `json:"blockhash"`
	BlockTime    *int64            `json:"blockTime"`
	Transactions []transactionJSON `json:"transactions"`
}

func fromBlockEvent(e event.SolanaBlockEvent) blockEventJSON {
	transactions := make([]transactionJSON, len(e.SolanaTransactions()))
	for i, tx := range e.SolanaTransactions() {
		transactions[i] = fromTransaction(tx)
	}
	return blockEventJSON{
		NodeID:       e.NodeID(),
		Slot:         e.Slot(),
		Blockhash:    e.Blockhash(),
		BlockTime:    e.BlockTime(),
		Transactions: transactions,
	}
}

func (j blockEventJSON) toDomain() (event.Event, error) {
	transactions := make([]event.SolanaTransaction, len(j.Transactions))
	for i, txJSON := range j.Transactions {
		tx, err := txJSON.toDomain()
		if err != nil {
			return nil, fmt.Errorf("transaction %d: %w", i, err)
		}
		transactions[i] = tx
	}
	return event.NewSolanaBlockEvent(j.NodeID, j.Slot, j.Blockhash, j.BlockTime, transactions)
}

// transactionJSON carries a SolanaTransaction: the transaction inside a block
// and both SolanaTransactionEvent and SolanaRawTransactionEvent, which only
// wrap one.
type transactionJSON struct {
	NodeID        uuid.UUID         `json:"nodeId"`
	Signature     string            `json:"signature"`
	Slot          uint64            `json:"slot"`
	Accounts      []string          `json:"accounts"`
	Instructions  []instructionJSON `json:"instructions"`
	Logs          []string          `json:"logs"`
	Err           *string           `json:"err"`
	DecodedReason *string           `json:"decodedReason"`
}

type instructionJSON struct {
	ProgramID string   `json:"programId"`
	Data      []byte   `json:"data"`
	Accounts  []string `json:"accounts"`
	Inner     bool     `json:"inner"`
	Index     int      `json:"index"`
}

func fromTransaction(tx event.SolanaTransaction) transactionJSON {
	instructions := make([]instructionJSON, len(tx.Instructions()))
	for i, instr := range tx.Instructions() {
		instructions[i] = instructionJSON{
			ProgramID: instr.ProgramID,
			Data:      instr.Data,
			Accounts:  instr.Accounts,
			Inner:     instr.Inner,
			Index:     instr.Index,
		}
	}
	return transactionJSON{
		NodeID:        tx.NodeID(),
		Signature:     tx.Signature(),
		Slot:          tx.Slot(),
		Accounts:      tx.Accounts(),
		Instructions:  instructions,
		Logs:          tx.Logs(),
		Err:           tx.Err(),
		DecodedReason: tx.DecodedReason(),
	}
}

func (j transactionJSON) toDomain() (event.SolanaTransaction, error) {
	instructions := make([]event.InstructionData, len(j.Instructions))
	for i, instr := range j.Instructions {
		instructions[i] = event.InstructionData{
			ProgramID: instr.ProgramID,
			Data:      instr.Data,
			Accounts:  instr.Accounts,
			Inner:     instr.Inner,
			Index:     instr.Index,
		}
	}
	tx, err := event.NewSolanaTransaction(j.NodeID, j.Signature, j.Slot, instructions, j.Accounts, j.Logs, j.Err)
	if err != nil {
		return event.SolanaTransaction{}, err
	}
	if j.DecodedReason != nil {
		tx = tx.WithDecodedReason(*j.DecodedReason)
	}
	return tx, nil
}

type contractEventJSON struct {
	NodeID     uuid.UUID       `json:"nodeId"`
	FilterID   uuid.UUID       `json:"filterId"`
	ProgramID  string          `json:"programId"`
	Signature  string          `json:"signature"`
	Slot       uint64          `json:"slot"`
	Index      int             `json:"index"`
	EventName  string          `json:"eventName"`
	Commitment string          `json:"commitment"`
	Parameters []parameterJSON `json:"parameters"`
}

func fromContractEvent(e event.SolanaContractEvent) (contractEventJSON, error) {
	parameters, err := fromParameters(e.Parameters())
	if err != nil {
		return contractEventJSON{}, err
	}
	return contractEventJSON{
		NodeID:     e.NodeID(),
		FilterID:   e.FilterID(),
		ProgramID:  e.ProgramID(),
		Signature:  e.Signature(),
		Slot:       e.Slot(),
		Index:      e.Index(),
		EventName:  e.EventName(),
		Commitment: e.Commitment().String(),
		Parameters: parameters,
	}, nil
}

func (j contractEventJSON) toDomain() (event.Event, error) {
	parameters, err := toParameters(j.Parameters)
	if err != nil {
		return nil, err
	}
	return event.NewSolanaContractEvent(
		j.NodeID,
		j.FilterID,
		j.ProgramID,
		j.Signature,
		j.Slot,
		j.Index,
		parameters,
		j.EventName,
		common.Commitment(j.Commitment),
	)
}

type evmBlockEventJSON struct {
	NodeID       uuid.UUID            `json:"nodeId"`
	Hash         string               `json:"hash"`
	LogsBloom    string               `json:"logsBloom"`
	Size         uint64               `json:"size"`
	GasUsed      uint64               `json:"gasUsed"`
	Timestamp    uint64               `json:"timestamp"`
	Transactions []evmTransactionJSON `json:"transactions"`
}

func fromEvmBlockEvent(e event.EvmBlockEvent) evmBlockEventJSON {
	transactions := make([]evmTransactionJSON, len(e.EvmTransactions()))
	for i, tx := range e.EvmTransactions() {
		transactions[i] = fromEvmTransaction(tx)
	}
	return evmBlockEventJSON{
		NodeID:       e.NodeID(),
		Hash:         e.Hash(),
		LogsBloom:    e.LogsBloom(),
		Size:         e.Size(),
		GasUsed:      e.GasUsed(),
		Timestamp:    e.Timestamp(),
		Transactions: transactions,
	}
}

func (j evmBlockEventJSON) toDomain() (event.Event, error) {
	transactions := make([]event.EvmTransaction, len(j.Transactions))
	for i, txJSON := range j.Transactions {
		tx, err := txJSON.toDomain()
		if err != nil {
			return nil, fmt.Errorf("transaction %d: %w", i, err)
		}
		transactions[i] = tx
	}
	return event.NewEvmBlockEvent(j.NodeID, j.Hash, j.LogsBloom, j.Size, j.GasUsed, j.Timestamp, transactions)
}

// evmTransactionJSON carries an EvmTransaction: the transaction inside a
// block and the EvmTransactionEvent, which only wraps one. Its *big.Int
// fields are decimal strings, since they may not fit a JSON number (up to
// 256 bits); a nil one is null.
type evmTransactionJSON struct {
	NodeID               uuid.UUID `json:"nodeId"`
	BlockHash            string    `json:"blockHash"`
	BlockNumber          uint64    `json:"blockNumber"`
	BlockTimestamp       uint64    `json:"blockTimestamp"`
	ChainID              *string   `json:"chainId"`
	From                 string    `json:"from"`
	To                   *string   `json:"to"`
	Gas                  uint64    `json:"gas"`
	GasPrice             *string   `json:"gasPrice"`
	MaxPriorityFeePerGas *string   `json:"maxPriorityFeePerGas"`
	MaxFeePerGas         *string   `json:"maxFeePerGas"`
	Hash                 string    `json:"hash"`
	Input                *string   `json:"input"`
	Nonce                uint64    `json:"nonce"`
	TransactionIndex     uint64    `json:"transactionIndex"`
	TransactionType      uint8     `json:"transactionType"`
	Value                *string   `json:"value"`
	LogsBloom            string    `json:"logsBloom"`
	Logs                 []logJSON `json:"logs"`
	RevertReason         *string   `json:"revertReason"`
}

type logJSON struct {
	NodeID           uuid.UUID `json:"nodeId"`
	Address          string    `json:"address"`
	Topics           []string  `json:"topics"`
	Data             string    `json:"data"`
	BlockNumber      uint64    `json:"blockNumber"`
	BlockHash        string    `json:"blockHash"`
	TransactionHash  string    `json:"transactionHash"`
	TransactionIndex uint64    `json:"transactionIndex"`
	Index            uint64    `json:"index"`
	Removed          bool      `json:"removed"`
}

func fromEvmTransaction(tx event.EvmTransaction) evmTransactionJSON {
	// A nil slice stays nil, as NewEvmTransaction keeps it
	var logs []logJSON
	if tx.Logs() != nil {
		logs = make([]logJSON, len(tx.Logs()))
		for i, l := range tx.Logs() {
			logs[i] = logJSON{
				NodeID:           l.NodeID(),
				Address:          l.Address(),
				Topics:           l.Topics(),
				Data:             l.Data(),
				BlockNumber:      l.BlockNumber(),
				BlockHash:        l.BlockHash(),
				TransactionHash:  l.TransactionHash(),
				TransactionIndex: l.TransactionIndex(),
				Index:            l.Index(),
				Removed:          l.Removed(),
			}
		}
	}
	return evmTransactionJSON{
		NodeID:               tx.NodeID(),
		BlockHash:            tx.BlockHash(),
		BlockNumber:          tx.BlockNumber(),
		BlockTimestamp:       tx.BlockTimestamp(),
		ChainID:              fromBigInt(tx.ChainID()),
		From:                 tx.From(),
		To:                   tx.To(),
		Gas:                  tx.Gas(),
		GasPrice:             fromBigInt(tx.GasPrice()),
		MaxPriorityFeePerGas: fromBigInt(tx.MaxPriorityFeePerGas()),
		MaxFeePerGas:         fromBigInt(tx.MaxFeePerGas()),
		Hash:                 tx.Hash(),
		Input:                tx.Input(),
		Nonce:                tx.Nonce(),
		TransactionIndex:     tx.TransactionIndex(),
		TransactionType:      tx.TransactionType(),
		Value:                fromBigInt(tx.Value()),
		LogsBloom:            tx.LogsBloom(),
		Logs:                 logs,
		RevertReason:         tx.RevertReason(),
	}
}

func (j evmTransactionJSON) toDomain() (event.EvmTransaction, error) {
	var logs []event.Log
	if j.Logs != nil {
		logs = make([]event.Log, len(j.Logs))
		for i, l := range j.Logs {
			log, err := event.NewLog(l.NodeID, l.Address, l.Topics, l.Data, l.BlockNumber, l.BlockHash,
				l.TransactionHash, l.TransactionIndex, l.Index, l.Removed)
			if err != nil {
				return event.EvmTransaction{}, fmt.Errorf("log %d: %w", i, err)
			}
			logs[i] = log
		}
	}
	chainID, err := toBigInt("chainId", j.ChainID)
	if err != nil {
		return event.EvmTransaction{}, err
	}
	gasPrice, err := toBigInt("gasPrice", j.GasPrice)
	if err != nil {
		return event.EvmTransaction{}, err
	}
	maxPriorityFeePerGas, err := toBigInt("maxPriorityFeePerGas", j.MaxPriorityFeePerGas)
	if err != nil {
		return event.EvmTransaction{}, err
	}
	maxFeePerGas, err := toBigInt("maxFeePerGas", j.MaxFeePerGas)
	if err != nil {
		return event.EvmTransaction{}, err
	}
	value, err := toBigInt("value", j.Value)
	if err != nil {
		return event.EvmTransaction{}, err
	}
	return event.NewEvmTransaction(j.NodeID, j.BlockHash, j.BlockNumber, j.BlockTimestamp, chainID, j.From, j.To,
		j.Gas, gasPrice, maxPriorityFeePerGas, maxFeePerGas, j.Hash, j.Input, j.Nonce, j.TransactionIndex,
		j.TransactionType, value, j.LogsBloom, logs, j.RevertReason)
}

// fromBigInt returns n as a decimal string, or nil when n is nil.
func fromBigInt(n *big.Int) *string {
	if n == nil {
		return nil
	}
	s := n.String()
	return &s
}

// toBigInt parses the decimal string s of the field name, or returns nil
// when s is nil.
func toBigInt(name string, s *string) (*big.Int, error) {
	if s == nil {
		return nil, nil
	}
	n, ok := new(big.Int).SetString(*s, 10)
	if !ok {
		return nil, fmt.Errorf("%s: invalid integer %q", name, *s)
	}
	return n, nil
}

type evmContractEventJSON struct {
	NodeID          uuid.UUID       `json:"nodeId"`
	FilterID        uuid.UUID       `json:"filterId"`
	ContractAddress string          `json:"contractAddress"`
	BlockHash       string          `json:"blockHash"`
	BlockNumber     uint64          `json:"blockNumber"`
	LogIndex        int             `json:"logIndex"`
	EventName       string          `json:"eventName"`
	Commitment      string          `json:"commitment"`
	Parameters      []parameterJSON `json:"parameters"`
}

// fromEvmContractEvent reads the EVM fields through the ContractEvent
// accessors EvmContractEvent maps them to: ProgramID is the contract address,
// Signature the block hash, Slot the block number and Index the log index.
func fromEvmContractEvent(e event.EvmContractEvent) (evmContractEventJSON, error) {
	parameters, err := fromParameters(e.Parameters())
	if err != nil {
		return evmContractEventJSON{}, err
	}
	return evmContractEventJSON{
		NodeID:          e.NodeID(),
		FilterID:        e.FilterID(),
		ContractAddress: e.ProgramID(),
		BlockHash:       e.Signature(),
		BlockNumber:     e.Slot(),
		LogIndex:        e.Index(),
		EventName:       e.EventName(),
		Commitment:      e.Commitment().String(),
		Parameters:      parameters,
	}, nil
}

func (j evmContractEventJSON) toDomain() (event.Event, error) {
	parameters, err := toParameters(j.Parameters)
	if err != nil {
		return nil, err
	}
	return event.NewEvmContractEvent(
		j.NodeID,
		j.FilterID,
		j.ContractAddress,
		j.BlockHash,
		j.BlockNumber,
		j.LogIndex,
		parameters,
		j.EventName,
		common.Commitment(j.Commitment),
	)
}
