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
	// lockTimeout bounds advisory-lock acquisition, including query time.
	lockTimeout = 30 * time.Second
	// unlockTimeout bounds the detached advisory unlock after Up returns.
	unlockTimeout = 5 * time.Second
	// lockRetries and unlockRetries only limit Goose's retries; lockTimeout and
	// unlockTimeout bound each call as a whole. The startup context remains
	// authoritative.
	lockRetries   = 30
	unlockRetries = 5
)

// sessionDeadlines bounds both advisory-lock calls. Goose waits one second
// between failed attempts and each pg_try_advisory_lock query adds its own
// time, so retry counts alone do not cap acquisition; a stalled query could
// consume the rest of startupTimeout. SessionUnlock additionally runs on a
// detached context, so neither the startup deadline nor retry limits stop a
// pg_advisory_unlock query that never returns.
type sessionDeadlines struct {
	lock.SessionLocker
	lockTimeout   time.Duration
	unlockTimeout time.Duration
}

func (l sessionDeadlines) SessionLock(ctx context.Context, conn *sql.Conn) error {
	ctx, cancel := context.WithTimeout(ctx, l.lockTimeout)
	defer cancel()
	return l.SessionLocker.SessionLock(ctx, conn)
}

func (l sessionDeadlines) SessionUnlock(ctx context.Context, conn *sql.Conn) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), l.unlockTimeout)
	defer cancel()
	return l.SessionLocker.SessionUnlock(ctx, conn)
}
