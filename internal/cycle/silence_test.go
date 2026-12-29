package cycle

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Florian418/capsulor/internal/proxmox"
)

// A one-hour outage used to give the same warning 360 times, once per cycle.
func TestRunOnceLogsEachOutageOnce(t *testing.T) {
	const failure = "incomplete observation"
	const recovery = "Forgejo and Proxmox are answering again"

	s := newScene(t)
	s.forge.attempts = nil
	steps := []struct {
		name          string
		after         time.Duration
		forgejo       string // Forgejo's error, empty if it answers
		proxmoxSilent bool
		want          []string // empty: nothing in the log
	}{
		{name: "everyone answers"},
		{name: "Forgejo goes silent", after: 10 * time.Second, forgejo: "connection refused", want: []string{failure, "connection refused"}},
		{name: "still silent, with another error", after: 20 * time.Second, forgejo: "timed out"},
		{name: "Proxmox goes silent too", after: 30 * time.Second, forgejo: "timed out", proxmoxSilent: true, want: []string{failure, "timed out", "VM silent"}},
		{name: "both still silent", after: 40 * time.Second, forgejo: "timed out", proxmoxSilent: true},
		{name: "Forgejo comes back alone", after: 50 * time.Second, proxmoxSilent: true, want: []string{failure, "VM silent"}},
		{name: "everyone comes back", after: 70 * time.Second, want: []string{recovery, "duration=1m0s"}},
		{name: "everyone still answers", after: 80 * time.Second},
		{name: "new outage", after: 100 * time.Second, proxmoxSilent: true, want: []string{failure, "VM silent"}},
		{name: "back again", after: 105 * time.Second, want: []string{recovery, "duration=5s"}},
	}

	for _, step := range steps {
		output := logsOf(s, func(s *scene) {
			s.cycle.now = func() time.Time { return start.Add(step.after) }
			s.forge.attemptsErr = nil
			if step.forgejo != "" {
				s.forge.attemptsErr = errors.New(step.forgejo)
			}
			s.hypervisor.states = map[int]proxmox.State{134: {}}
			if step.proxmoxSilent {
				s.hypervisor.states = nil
			}
		})
		if lines := strings.Count(output, "\n"); lines != min(len(step.want), 1) {
			t.Errorf("%s: %d log line(s), want %d:\n%s", step.name, lines, min(len(step.want), 1), output)
		}
		for _, want := range step.want {
			if !strings.Contains(output, want) {
				t.Errorf("%s: %q missing:\n%s", step.name, want, output)
			}
		}
	}
}
