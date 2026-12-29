package cycle

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Florian418/capsulor/internal/proxmox"
)

func TestCheck(t *testing.T) {
	bothOff := map[int]proxmox.State{134: {}, 135: {}}
	tests := []struct {
		name       string
		forge      fakeForge
		hypervisor fakeHypervisor
		want       []string // morceaux attendus dans l'erreur ; aucun si tout va bien
	}{
		{name: "tout va bien", hypervisor: fakeHypervisor{states: bothOff}},
		{name: "Forgejo muet", forge: fakeForge{runnersErr: errors.New("Forgejo muet")}, hypervisor: fakeHypervisor{states: bothOff}, want: []string{"Forgejo muet"}},
		{
			name:       "droits manquants sur les deux VM : citer les deux",
			hypervisor: fakeHypervisor{states: bothOff, denied: map[int]bool{134: true, 135: true}},
			want:       []string{"droits de la VM 134", "droits de la VM 135"},
		},
		{
			name:       "droits manquants sur la seconde VM seulement",
			hypervisor: fakeHypervisor{states: bothOff, denied: map[int]bool{135: true}},
			want:       []string{"droits de la VM 135"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			log := &journal{}
			test.forge.journal, test.hypervisor.journal = log, log
			err := newTestCycle(&test.forge, &test.hypervisor, []Capsule{capsule1, capsule1Bis}).Check(context.Background())
			if (err != nil) != (len(test.want) > 0) {
				t.Errorf("erreur %v, attendu %q", err, test.want)
			}
			for _, want := range test.want {
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Errorf("%q manque dans l'erreur : %v", want, err)
				}
			}
			if len(log.calls) != 0 {
				t.Errorf("le contrôle ne doit rien modifier, obtenu %q", log.calls)
			}
		})
	}
}
