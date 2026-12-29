package cycle

import (
	"context"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Florian418/capsulor/internal/decision"
)

// synctest fournit une horloge simulée : ces tests ne durent pas vraiment plusieurs secondes.

type countingForge struct {
	*fakeForge
	passes int
}

func (f *countingForge) Attempts(ctx context.Context) ([]decision.Attempt, error) {
	f.passes++
	return f.fakeForge.Attempts(ctx)
}

func TestRunRepeats(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newScene(t)
		s.forge.attempts = nil
		forge := &countingForge{fakeForge: s.forge}
		s.cycle.forge = forge

		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { s.cycle.Run(ctx, 10*time.Second); close(done) }()

		time.Sleep(25 * time.Second)
		cancel()
		synctest.Wait()
		select {
		case <-done:
		default:
			t.Fatal("la boucle ne s'arrête pas")
		}
		if forge.passes != 3 {
			t.Errorf("%d passages en 25 secondes, attendu 3 (à 0, 10 et 20 secondes)", forge.passes)
		}
	})
}

// slowHypervisor met 5 secondes à remettre une VM à neuf, sauf si on l'interrompt.
type slowHypervisor struct{ *fakeHypervisor }

func (h slowHypervisor) Rollback(ctx context.Context, vmid int, snapshot string) error {
	select {
	case <-time.After(5 * time.Second):
		return h.fakeHypervisor.Rollback(ctx, vmid, snapshot)
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestRunFinishesPassBeforeStopping(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newScene(t)
		s.cycle.hypervisor = slowHypervisor{s.hypervisor}

		ctx, cancel := context.WithCancel(context.Background())
		go func() { time.Sleep(2 * time.Second); cancel() }()
		s.cycle.Run(ctx, 10*time.Second)

		if want := []string{callRollback, callStart, callCreate}; !slices.Equal(s.journal.calls, want) {
			t.Errorf("obtenu %q, attendu %q : un lancement commencé doit aller au bout", s.journal.calls, want)
		}
	})
}
