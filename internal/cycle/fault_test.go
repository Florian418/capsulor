package cycle

import (
	"fmt"
	"testing"
)

// Chaque panne de la VM ou du job touche le premier job, puis le second, qui arrive sur une VM déjà
// salie. Elle se produit seule, puis avec un arrêt brutal de Capsulor à différents moments.
func TestSurvivesEachFault(t *testing.T) {
	// Quarante minutes : trop court pour que la durée maximale d'un job, deux heures, cache un autre délai manqué.
	const short, long = 240, 900
	tests := []struct {
		name   string
		faults faults
		passes int
	}{
		{name: "remise à neuf ratée trois fois (P1)", faults: faults{rollback: 3}, passes: short},
		{name: "allumage raté (P2)", faults: faults{start: 1}, passes: short},
		{name: "agent muet (P2)", faults: faults{agent: 1}, passes: short},
		{name: "job retenu (P3)", faults: faults{held: 1}, passes: short},
		{name: "job annulé (P3)", faults: faults{canceled: 1}, passes: short},
		{name: "job sans fin (P4)", faults: faults{endless: 1}, passes: long},
		{name: "VM restée allumée après le job (P5)", faults: faults{hung: 1}, passes: short},
	}
	for _, test := range tests {
		for _, faultsFrom := range []int{2, 1} {
			for crashAt := 0; crashAt <= 100; crashAt += 5 { // zéro : pas d'arrêt brutal
				t.Run(fmt.Sprintf("%s, %d jobs restants, arrêt à l'appel %d", test.name, faultsFrom, crashAt), func(t *testing.T) {
					w := newWorld(t, capsule1)
					w.faults, w.faultsFrom, w.crashAt = test.faults, faultsFrom, crashAt
					w.live(test.passes)
					w.check()
					if w.faults != (faults{}) {
						t.Errorf("la panne n'a pas eu lieu : %+v", w.faults)
					}
				})
			}
		}
	}
}
