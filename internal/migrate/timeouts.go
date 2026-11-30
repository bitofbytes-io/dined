package migrate

import (
	"context"
	"database/sql"
	"time"

	"github.com/pressly/goose/v3/lock"
)

// Keep these budgets aligned in Dined and Learnd and below the deployment's
// 90-second healthcheck start period: connect 10s + migrate 60s + cleanup 5s.
const (
	// startupTimeout bounds connection acquisition, lock waiting, SQL, and the
	// final version check.
	startupTimeout = 60 * time.Second
	// unlockTimeout bounds the detached advisory unlock after Up returns.
	unlockTimeout = 5 * time.Second
	// Goose retries once per second, so lockRetries is also the lock wait (30s)
	// budget. The startup context remains authoritative. unlockRetries only
	// limits retries; unlockTimeout bounds the unlock call as a whole.
	lockRetries   = 30
	unlockRetries = 5
)

// unlockDeadline bounds SessionUnlock. Goose runs it on a detached context, so
// the startup deadline does not apply, and retry limits do not stop a single
// pg_advisory_unlock query that never returns.
type unlockDeadline struct {
	lock.SessionLocker
	timeout time.Duration
}

func (l unlockDeadline) SessionUnlock(ctx context.Context, conn *sql.Conn) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), l.timeout)
	defer cancel()
	return l.SessionLocker.SessionUnlock(ctx, conn)
}
