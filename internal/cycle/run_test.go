package cycle

import (
	"context"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Florian418/capsulor/internal/decision"
)

// synctest provides a simulated clock: these tests do not really last several seconds.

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
			t.Fatal("the loop does not stop")
		}
		if forge.passes != 3 {
			t.Errorf("%d cycles in 25 seconds, want 3 (at 0, 10 and 20 seconds)", forge.passes)
		}
	})
}

// slowHypervisor takes 5 seconds to reset a VM, unless it is interrupted.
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
			t.Errorf("got %q, want %q: a launch that has started must run to its end", s.journal.calls, want)
		}
	})
}
