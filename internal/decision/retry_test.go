package decision

import (
	"slices"
	"testing"
	"time"
)

func TestRetryDelay(t *testing.T) {
	tests := []struct {
		count int
		want  time.Duration
	}{
		{count: 0, want: 0},
		{count: 1, want: 1 * time.Minute},
		{count: 2, want: 2 * time.Minute},
		{count: 3, want: 4 * time.Minute},
		{count: 6, want: 32 * time.Minute},
		{count: 7, want: time.Hour},
		{count: 1000, want: time.Hour},
	}

	for _, test := range tests {
		got := retryDelay(test.count)
		if got != test.want {
			t.Errorf("après %d échec(s) : obtenu %v, attendu %v", test.count, got, test.want)
		}
	}
}

func TestDecideAfterFailures(t *testing.T) {
	config := Config{Labels: []string{"docker"}, MaxJobDuration: 2 * time.Hour}
	tooSoon := Failures{Count: 2, SinceLast: 2*time.Minute - time.Second}
	longEnough := Failures{Count: 2, SinceLast: 2 * time.Minute}

	free := Capsule{Name: "capsule-1"}
	otherFree := Capsule{Name: "capsule-2"}
	oldest := Attempt{ID: 1, Handle: "handle-oldest", Status: Waiting, Labels: []string{"docker"}}
	newest := Attempt{ID: 2, Handle: "handle-newest", Status: Waiting, Labels: []string{"docker"}}

	brokenCapsule, repairedCapsule := free, free
	brokenCapsule.Failures = tooSoon
	repairedCapsule.Failures = longEnough
	failedAttempt, retriedAttempt := oldest, oldest
	failedAttempt.Failures = tooSoon
	retriedAttempt.Failures = longEnough

	tests := []struct {
		name     string
		capsules []Capsule
		attempts []Attempt
		want     []Launch
	}{
		{
			name:     "la capsule a échoué il y a trop peu de temps : patienter (P1)",
			capsules: []Capsule{brokenCapsule},
			attempts: []Attempt{oldest},
			want:     nil,
		},
		{
			name:     "la première capsule a échoué, la seconde va bien : prendre la seconde (P1)",
			capsules: []Capsule{brokenCapsule, otherFree},
			attempts: []Attempt{oldest},
			want:     []Launch{{Capsule: "capsule-2", Handle: "handle-oldest"}},
		},
		{
			name:     "la capsule a assez attendu : réessayer (P1)",
			capsules: []Capsule{repairedCapsule},
			attempts: []Attempt{oldest},
			want:     []Launch{{Capsule: "capsule-1", Handle: "handle-oldest"}},
		},
		{
			name:     "la plus ancienne tentative a échoué : servir la suivante sans attendre (P8)",
			capsules: []Capsule{free},
			attempts: []Attempt{newest, failedAttempt},
			want:     []Launch{{Capsule: "capsule-1", Handle: "handle-newest"}},
		},
		{
			name:     "la tentative a assez attendu : elle retrouve sa place, la première (P8)",
			capsules: []Capsule{free},
			attempts: []Attempt{newest, retriedAttempt},
			want:     []Launch{{Capsule: "capsule-1", Handle: "handle-oldest"}},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			observation := Observation{ForgejoOK: true, ProxmoxOK: true, Attempts: test.attempts, Capsules: test.capsules}
			got := Decide(config, observation).Launches
			if !slices.Equal(got, test.want) {
				t.Errorf("obtenu %v, attendu %v", got, test.want)
			}
		})
	}
}
