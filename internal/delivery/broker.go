// Package delivery carries durable job IDs. PostgreSQL owns job state and retries.
package delivery

import (
	"context"
	"strconv"
)

// Broker supports one concurrent publisher and consumer. Consume acknowledges
// a job only when the handler returns nil. Close and reconnect after it exits.
type Broker interface {
	Publish(context.Context, int64) error
	Consume(context.Context, func(context.Context, int64) error) error
	Close()
}

func jobID(data []byte) (int64, bool) {
	if len(data) == 0 || len(data) > 19 || data[0] < '1' || data[0] > '9' {
		return 0, false
	}
	id, err := strconv.ParseInt(string(data), 10, 64)
	return id, err == nil
}
