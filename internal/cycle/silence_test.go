package cycle

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Florian418/capsulor/internal/proxmox"
)

// Une panne d'une heure donnait 360 fois le même avertissement, un par passage.
func TestRunOnceLogsEachOutageOnce(t *testing.T) {
	const failure = "observation incomplète"
	const recovery = "Forgejo et Proxmox répondent de nouveau"

	s := newScene(t)
	s.forge.attempts = nil
	steps := []struct {
		name          string
		after         time.Duration
		forgejo       string // erreur de Forgejo, vide s'il répond
		proxmoxSilent bool
		want          []string // vide : rien au journal
	}{
		{name: "tout répond"},
		{name: "Forgejo se tait", after: 10 * time.Second, forgejo: "connexion refusée", want: []string{failure, "connexion refusée"}},
		{name: "toujours muet, avec une autre erreur", after: 20 * time.Second, forgejo: "délai dépassé"},
		{name: "Proxmox se tait aussi", after: 30 * time.Second, forgejo: "délai dépassé", proxmoxSilent: true, want: []string{failure, "délai dépassé", "VM muette"}},
		{name: "les deux toujours muets", after: 40 * time.Second, forgejo: "délai dépassé", proxmoxSilent: true},
		{name: "Forgejo revient seul", after: 50 * time.Second, proxmoxSilent: true, want: []string{failure, "VM muette"}},
		{name: "tout revient", after: 70 * time.Second, want: []string{recovery, "duration=1m0s"}},
		{name: "tout répond encore", after: 80 * time.Second},
		{name: "nouvelle panne", after: 100 * time.Second, proxmoxSilent: true, want: []string{failure, "VM muette"}},
		{name: "nouveau retour", after: 105 * time.Second, want: []string{recovery, "duration=5s"}},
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
			t.Errorf("%s : %d ligne(s) au journal, attendu %d :\n%s", step.name, lines, min(len(step.want), 1), output)
		}
		for _, want := range step.want {
			if !strings.Contains(output, want) {
				t.Errorf("%s : %q manque :\n%s", step.name, want, output)
			}
		}
	}
}
