package decision

import "time"

const (
	firstRetryDelay = time.Minute
	maxRetryDelay   = time.Hour
)

// Failures counts the consecutive failures of a capsule or an attempt.
type Failures struct {
	Count     int
	SinceLast time.Duration // time since the last failure
}

// mustWait tells whether it is too early to try again.
func (f Failures) mustWait() bool {
	return f.SinceLast < retryDelay(f.Count)
}

// retryDelay returns the wait before another try: 1, 2, 4… minutes, 1 hour at most.
func retryDelay(count int) time.Duration {
	if count == 0 {
		return 0
	}
	delay := firstRetryDelay
	for range count - 1 {
		delay = min(delay*2, maxRetryDelay)
	}
	return delay
}
