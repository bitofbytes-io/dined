package migrate

import "time"

// Keep these budgets aligned in Dined and Learnd and below the deployment's
// 90-second healthcheck start period: connect 10s + migrate 60s + cleanup 5s.
const (
	// startupTimeout bounds connection acquisition, lock waiting, SQL, and the
	// final version check.
	startupTimeout = 60 * time.Second
	// Goose retries once per second, so these counts are also the lock wait
	// (30s) and cleanup (5s) budgets. The startup context remains authoritative.
	lockRetries   = 30
	unlockRetries = 5
)
