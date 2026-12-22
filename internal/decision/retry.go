package decision

import "time"

const (
	firstRetryDelay = time.Minute
	maxRetryDelay   = time.Hour
)

// Failures (échecs) compte les échecs de suite d'une capsule ou d'une tentative.
type Failures struct {
	Count     int
	SinceLast time.Duration // temps écoulé depuis le dernier échec
}

// mustWait dit s'il est trop tôt pour réessayer.
func (f Failures) mustWait() bool {
	return f.SinceLast < retryDelay(f.Count)
}

// retryDelay donne l'attente avant un nouvel essai : 1, 2, 4… minutes, au plus 1 heure.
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
