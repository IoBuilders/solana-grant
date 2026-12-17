package event

import (
	"math/big"

	"github.com/google/uuid"
	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/domain/domainerrors"
)

type EvmTransaction struct {
	nodeID uuid.UUID

	blockHash            string
	blockNumber          uint64
	blockTimestamp       uint64
	chainID              *big.Int
	from                 string
	to                   *string
	gas                  uint64
	gasPrice             *big.Int
	maxPriorityFeePerGas *big.Int
	maxFeePerGas         *big.Int
	hash                 string
	input                *string
	nonce                uint64
	transactionIndex     uint64
	transactionType      uint8
	value                *big.Int
	logsBloom            string
	logs                 []Log
	revertReason         *string
}

func NewEvmTransaction(nodeID uuid.UUID,
	blockHash string,
	blockNumber uint64,
	blockTimestamp uint64,
	chainID *big.Int,
	from string,
	to *string,
	gas uint64,
	gasPrice *big.Int,
	maxPriorityFeePerGas *big.Int,
	maxFeePerGas *big.Int,
	hash string,
	input *string,
	nonce uint64,
	transactionIndex uint64,
	transactionType uint8,
	value *big.Int,
	logsBloom string,
	logs []Log,
	revertReason *string) (EvmTransaction, error) {
	if nodeID == uuid.Nil {
		return EvmTransaction{}, domainerrors.NewEmptyFieldError("NodeID", "EvmTransaction")
	}
	if blockHash == "" {
		return EvmTransaction{}, domainerrors.NewEmptyFieldError("BlockHash", "EvmTransaction")
	}
	if from == "" {
		return EvmTransaction{}, domainerrors.NewEmptyFieldError("From", "EvmTransaction")
	}
	if hash == "" {
		return EvmTransaction{}, domainerrors.NewEmptyFieldError("Hash", "EvmTransaction")
	}
	return EvmTransaction{
		nodeID:               nodeID,
		blockHash:            blockHash,
		blockNumber:          blockNumber,
		blockTimestamp:       blockTimestamp,
		chainID:              chainID,
		from:                 from,
		to:                   to,
		gas:                  gas,
		gasPrice:             gasPrice,
		maxPriorityFeePerGas: maxPriorityFeePerGas,
		maxFeePerGas:         maxFeePerGas,
		hash:                 hash,
		input:                input,
		nonce:                nonce,
		transactionIndex:     transactionIndex,
		transactionType:      transactionType,
		value:                value,
		logsBloom:            logsBloom,
		logs:                 logs,
		revertReason:         revertReason,
	}, nil
}

func (t EvmTransaction) NodeID() uuid.UUID {
	return t.nodeID
}

func (t EvmTransaction) Id() string {
	return t.hash
}

func (t EvmTransaction) HasError() bool {
	return t.revertReason != nil
}

func (t EvmTransaction) BlockHash() string {
	return t.blockHash
}

func (t EvmTransaction) BlockNumber() uint64 {
	return t.blockNumber
}

func (t EvmTransaction) BlockTimestamp() uint64 {
	return t.blockTimestamp
}

func (t EvmTransaction) ChainID() *big.Int {
	return t.chainID
}

func (t EvmTransaction) From() string {
	return t.from
}

func (t EvmTransaction) To() *string {
	return t.to
}

func (t EvmTransaction) Gas() uint64 {
	return t.gas
}

func (t EvmTransaction) GasPrice() *big.Int {
	return t.gasPrice
}

func (t EvmTransaction) MaxPriorityFeePerGas() *big.Int {
	return t.maxPriorityFeePerGas
}

func (t EvmTransaction) MaxFeePerGas() *big.Int {
	return t.maxFeePerGas
}

func (t EvmTransaction) Hash() string {
	return t.hash
}

func (t EvmTransaction) Input() *string {
	return t.input
}

func (t EvmTransaction) Nonce() uint64 {
	return t.nonce
}

func (t EvmTransaction) TransactionIndex() uint64 {
	return t.transactionIndex
}

func (t EvmTransaction) TransactionType() uint8 {
	return t.transactionType
}

func (t EvmTransaction) Value() *big.Int {
	return t.value
}

func (t EvmTransaction) LogsBloom() string {
	return t.logsBloom
}

func (t EvmTransaction) Logs() []Log {
	return t.logs
}

func (t EvmTransaction) RevertReason() *string {
	return t.revertReason
}

// ToEvmTransactionEvent converts t into the EvmTransactionEvent dispatched
// for it once a TransactionFilter has matched it. t is already fully
// validated, so this conversion cannot fail.
func (t EvmTransaction) ToEvmTransactionEvent() EvmTransactionEvent {
	return EvmTransactionEvent{EvmTransaction: t}
}

type Log struct {
	nodeID uuid.UUID

	address          string
	topics           []string
	data             string
	blockNumber      uint64
	blockHash        string
	transactionHash  string
	transactionIndex uint64
	index            uint64
	removed          bool
}

func NewLog(nodeID uuid.UUID,
	address string,
	topics []string,
	data string,
	blockNumber uint64,
	blockHash string,
	transactionHash string,
	transactionIndex uint64,
	index uint64,
	removed bool) (Log, error) {
	if nodeID == uuid.Nil {
		return Log{}, domainerrors.NewEmptyFieldError("NodeID", "Log")
	}
	if address == "" {
		return Log{}, domainerrors.NewEmptyFieldError("Address", "Log")
	}
	if blockHash == "" {
		return Log{}, domainerrors.NewEmptyFieldError("BlockHash", "Log")
	}
	if transactionHash == "" {
		return Log{}, domainerrors.NewEmptyFieldError("TransactionHash", "Log")
	}
	return Log{
		nodeID:           nodeID,
		address:          address,
		topics:           topics,
		data:             data,
		blockNumber:      blockNumber,
		blockHash:        blockHash,
		transactionHash:  transactionHash,
		transactionIndex: transactionIndex,
		index:            index,
		removed:          removed,
	}, nil
}

func (l Log) NodeID() uuid.UUID {
	return l.nodeID
}

func (l Log) Address() string {
	return l.address
}

func (l Log) Topics() []string {
	return l.topics
}

func (l Log) Data() string {
	return l.data
}

func (l Log) BlockNumber() uint64 {
	return l.blockNumber
}

func (l Log) BlockHash() string {
	return l.blockHash
}

func (l Log) TransactionHash() string {
	return l.transactionHash
}

func (l Log) TransactionIndex() uint64 {
	return l.transactionIndex
}

func (l Log) Index() uint64 {
	return l.index
}

func (l Log) Removed() bool {
	return l.removed
}

// EvmTransactionEvent is the EVM implementation of TransactionEvent: an
// EvmTransaction that has matched an active TransactionFilter and is being
// dispatched/persisted.
type EvmTransactionEvent struct {
	EvmTransaction
}

func NewEvmTransactionEvent(nodeID uuid.UUID,
	blockHash string,
	blockNumber uint64,
	blockTimestamp uint64,
	chainID *big.Int,
	from string,
	to *string,
	gas uint64,
	gasPrice *big.Int,
	maxPriorityFeePerGas *big.Int,
	maxFeePerGas *big.Int,
	hash string,
	input *string,
	nonce uint64,
	transactionIndex uint64,
	transactionType uint8,
	value *big.Int,
	logsBloom string,
	logs []Log,
	revertReason *string) (EvmTransactionEvent, error) {
	tx, err := NewEvmTransaction(nodeID, blockHash, blockNumber, blockTimestamp, chainID, from, to, gas, gasPrice,
		maxPriorityFeePerGas, maxFeePerGas, hash, input, nonce, transactionIndex, transactionType, value, logsBloom,
		logs, revertReason)
	if err != nil {
		return EvmTransactionEvent{}, err
	}
	return tx.ToEvmTransactionEvent(), nil
}

func (t EvmTransactionEvent) EventID() uuid.UUID {
	return GenID(t.nodeID, t.hash)
}

func (t EvmTransactionEvent) EventType() Type {
	return TypeTransaction
}

var _ TransactionEvent = EvmTransactionEvent{}
