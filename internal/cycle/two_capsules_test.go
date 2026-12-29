package cycle

import (
	"fmt"
	"testing"
)

// A second capsule in the configuration is enough: both jobs run at the same time, each in its own VM,
// even if Capsulor is killed before or after any of its calls.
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
		t.Errorf("%d job(s) at the same time, want 2", reference.peak)
	}

	if reference.lastID != 2 {
		t.Errorf("%d runners created for 2 jobs: a capsule was launched for nothing", reference.lastID)
	}

	last := min(reference.calls, 200)
	for crashAt := 1; crashAt <= last; crashAt++ {
		for _, afterwards := range []bool{false, true} {
			t.Run(fmt.Sprintf("call %d, after=%t", crashAt, afterwards), func(t *testing.T) {
				run(t, crashAt, afterwards)
			})
		}
	}
}
