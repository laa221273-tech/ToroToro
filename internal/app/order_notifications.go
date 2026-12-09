package app

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

type notificationResult struct {
	delivered  bool
	outcome    string
	retryAfter time.Duration
}

type notificationQueue struct {
	db      catalogDatabase
	deliver func(context.Context, int64) notificationResult
}

// A leased row survives process loss. Another worker can reclaim it after a minute.
// The attempt number prevents a late result from overwriting the new worker's result.
func (q notificationQueue) processOne(ctx context.Context) (bool, error) {
	var number int64
	var attempt int
	err := q.db.QueryRow(ctx, `
		WITH due AS (
			SELECT order_number FROM order_notifications WHERE sent_at IS NULL AND next_attempt_at <= now()
			ORDER BY next_attempt_at, order_number LIMIT 1 FOR UPDATE SKIP LOCKED
		), claimed AS (
			UPDATE order_notifications n SET attempts=attempts+1, next_attempt_at=now()+interval '1 minute'
			FROM due WHERE n.order_number=due.order_number RETURNING n.order_number, n.attempts
		)
		INSERT INTO order_notification_attempts(order_number,attempt)
		SELECT order_number,attempts FROM claimed RETURNING order_number,attempt`).Scan(&number, &attempt)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	result := q.deliver(ctx, number)
	delay := max(time.Second*time.Duration(5<<min(attempt-1, 8)), result.retryAfter)
	_, err = q.db.Exec(ctx, `WITH recorded AS (
		UPDATE order_notification_attempts SET finished_at=clock_timestamp(), result=$3
		WHERE order_number=$1 AND attempt=$2 RETURNING order_number
	)
	UPDATE order_notifications n SET
		sent_at=CASE WHEN $4::boolean THEN clock_timestamp() END,
		next_attempt_at=clock_timestamp()+make_interval(secs => $5)
	FROM recorded WHERE n.order_number=recorded.order_number AND n.attempts=$2`,
		number, attempt, result.outcome, result.delivered, delay.Seconds())
	return true, err
}
