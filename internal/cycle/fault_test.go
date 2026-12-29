package cycle

import (
	"fmt"
	"testing"
)

// Each fault of the VM or the job hits the first job, then the second one, which arrives on a VM that is
// already dirty. It happens alone, then with Capsulor killed at different moments.
func TestSurvivesEachFault(t *testing.T) {
	// Forty minutes: too short for the maximum job duration, two hours, to hide another missed delay.
	const short, long = 240, 900
	tests := []struct {
		name   string
		faults faults
		passes int
	}{
		{name: "reset failed three times (P1)", faults: faults{rollback: 3}, passes: short},
		{name: "failed power-on (P2)", faults: faults{start: 1}, passes: short},
		{name: "silent agent (P2)", faults: faults{agent: 1}, passes: short},
		{name: "job held back (P3)", faults: faults{held: 1}, passes: short},
		{name: "job cancelled (P3)", faults: faults{canceled: 1}, passes: short},
		{name: "endless job (P4)", faults: faults{endless: 1}, passes: long},
		{name: "VM still on after the job (P5)", faults: faults{hung: 1}, passes: short},
	}
	for _, test := range tests {
		for _, faultsFrom := range []int{2, 1} {
			for crashAt := 0; crashAt <= 100; crashAt += 5 { // zero: not killed
				t.Run(fmt.Sprintf("%s, %d jobs left, killed at call %d", test.name, faultsFrom, crashAt), func(t *testing.T) {
					w := newWorld(t, capsule1)
					w.faults, w.faultsFrom, w.crashAt = test.faults, faultsFrom, crashAt
					w.live(test.passes)
					w.check()
					if w.faults != (faults{}) {
						t.Errorf("the fault did not happen: %+v", w.faults)
					}
				})
			}
		}
	}
}
