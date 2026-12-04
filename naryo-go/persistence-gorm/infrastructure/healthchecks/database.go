package persistencegormhealthchecks

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"gitlab.com/iobuilders/projects/eng/iob-core/naryo-go/core/app/observability/health"
)

type DatabaseChecker struct {
	name string
	db   *sql.DB
}

func NewDatabaseChecker(name string, db *sql.DB) *DatabaseChecker {
	return &DatabaseChecker{
		name: name,
		db:   db,
	}
}

func (d *DatabaseChecker) Name() string {
	return d.name
}

func (d *DatabaseChecker) Check(ctx context.Context) health.CheckResult {
	start := time.Now()
	err := d.db.PingContext(ctx)
	if err != nil {
		return health.NewDownCheckResult(fmt.Errorf("ping failed: %w", err), start)
	}
	return health.NewUpCheckResult(start)
}

var _ health.Checker = (*DatabaseChecker)(nil)
