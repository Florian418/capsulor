package decision

import (
	"slices"
	"testing"
	"time"
)

func TestDecideConflicts(t *testing.T) {
	config := Config{Labels: []string{"docker", "arm"}, MaxJobDuration: 2 * time.Hour}
	waiting := Attempt{ID: 1, Handle: "handle-waiting", Status: Waiting, Labels: []string{"docker"}}
	launch := []Launch{{Capsule: "capsule-1", Handle: "handle-waiting"}}

	tests := []struct {
		name          string
		runners       []Runner
		wantConflicts []string
		wantLaunches  []Launch
	}{
		{
			name:         "aucun autre runner : lancer",
			wantLaunches: launch,
		},
		{
			name:         "un autre runner, sans label commun : lancer",
			runners:      []Runner{{Name: "autre", Labels: []string{"windows"}}},
			wantLaunches: launch,
		},
		{
			name:          "un autre runner porte un de nos labels parmi les siens : le signaler, ne rien lancer (R10)",
			runners:       []Runner{{Name: "autre", Labels: []string{"windows", "docker"}}},
			wantConflicts: []string{"autre"},
		},
		{
			name:         "le runner d'une de nos capsules porte nos labels : c'est normal",
			runners:      []Runner{{Name: "capsulor-capsule-2-handle", Labels: []string{"docker"}}},
			wantLaunches: launch,
		},
		{
			name:          "nom ressemblant au nôtre, capsule inconnue : le signaler (R10)",
			runners:       []Runner{{Name: "capsulor-ailleurs-handle", Labels: []string{"docker"}}},
			wantConflicts: []string{"capsulor-ailleurs-handle"},
		},
		{
			name: "plusieurs runners : signaler chaque étranger, et lui seul (R10)",
			runners: []Runner{
				{Name: "capsulor-capsule-1-handle", Labels: []string{"docker"}},
				{Name: "autre-1", Labels: []string{"docker"}},
				{Name: "autre-2", Labels: []string{"arm"}},
			},
			wantConflicts: []string{"autre-1", "autre-2"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			observation := Observation{
				ForgejoOK: true,
				ProxmoxOK: true,
				Attempts:  []Attempt{waiting},
				Capsules:  []Capsule{{Name: "capsule-1"}, {Name: "capsule-2"}},
				Runners:   test.runners,
			}
			got := Decide(config, observation)
			if !slices.Equal(got.Conflicts, test.wantConflicts) {
				t.Errorf("conflits obtenus %v, attendus %v", got.Conflicts, test.wantConflicts)
			}
			if !slices.Equal(got.Launches, test.wantLaunches) {
				t.Errorf("lancements obtenus %v, attendus %v", got.Launches, test.wantLaunches)
			}
		})
	}
}

func TestDecideStopsDespiteConflict(t *testing.T) {
	config := Config{Labels: []string{"docker"}, MaxJobDuration: 2 * time.Hour}
	observation := Observation{
		ForgejoOK: true,
		ProxmoxOK: true,
		Capsules:  []Capsule{{Name: "capsule-1", PoweredOn: true, Handle: "handle-running", Uptime: 2 * time.Hour}},
		Runners:   []Runner{{Name: "autre", Labels: []string{"docker"}}},
	}
	want := []Stop{{Capsule: "capsule-1", Reason: TooLong}}

	got := Decide(config, observation).Stops
	if !slices.Equal(got, want) {
		t.Errorf("obtenu %v, attendu %v", got, want)
	}
}
