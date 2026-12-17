package db

type Transaction interface {
	Commit() error
	Rollback() error
	AfterCommit(fn func())
}
