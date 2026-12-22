package cycle

import (
	"fmt"
	"testing"
)

// Une seconde capsule dans la configuration suffit : les deux jobs tournent en même temps, chacun dans sa
// VM, même si Capsulor est arrêté brutalement avant ou après n'importe lequel de ses appels.
func TestTwoCapsules(t *testing.T) {
	run := func(t *testing.T, crashAt int, afterwards bool) *world {
		w := newWorld(t, capsule1, capsule1Bis)
		w.jobPasses = 12
		w.crashAt, w.afterwards = crashAt, afterwards
		w.live(120)
		w.check()
		return w
	}

	reference := run(t, 0, false)
	if reference.peak != 2 {
		t.Errorf("%d job(s) en même temps, 2 attendus", reference.peak)
	}

	if reference.lastID != 2 {
		t.Errorf("%d runners créés pour 2 jobs : une capsule a été lancée pour rien", reference.lastID)
	}

	last := min(reference.calls, 200)
	for crashAt := 1; crashAt <= last; crashAt++ {
		for _, afterwards := range []bool{false, true} {
			t.Run(fmt.Sprintf("appel %d, après=%t", crashAt, afterwards), func(t *testing.T) {
				run(t, crashAt, afterwards)
			})
		}
	}
}
