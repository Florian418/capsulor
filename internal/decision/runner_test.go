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

func TestDecideOrphanRunners(t *testing.T) {
	config := Config{Labels: []string{"docker"}, MaxJobDuration: 2 * time.Hour}
	off := Capsule{Name: "capsule-1"}
	on := Capsule{Name: "capsule-1", PoweredOn: true, Handle: "handle-a"}
	preparing := Capsule{Name: "capsule-1", Handle: "handle-a"}
	ours := Runner{ID: 7, Name: "capsulor-capsule-1-handle-a", Ephemeral: true, InOrganization: true}

	tests := []struct {
		name          string
		forgejoSilent bool
		proxmoxSilent bool
		capsules      []Capsule
		runners       []Runner
		want          []int64
	}{
		{
			name:     "capsule éteinte, son runner est resté : le supprimer (P7)",
			capsules: []Capsule{off},
			runners:  []Runner{ours},
			want:     []int64{7},
		},
		{
			name:     "capsule allumée : garder son runner",
			capsules: []Capsule{on},
			runners:  []Runner{ours},
		},
		{
			name:     "capsule vue éteinte, mais lancement en cours : garder son runner",
			capsules: []Capsule{preparing},
			runners:  []Runner{ours},
		},
		{
			name:     "capsule inconnue : ne pas y toucher (R5)",
			capsules: []Capsule{off},
			runners:  []Runner{{ID: 7, Name: "capsulor-ailleurs-handle-a", Ephemeral: true, InOrganization: true}},
		},
		{
			name:     "runner permanent : ne pas y toucher (R5)",
			capsules: []Capsule{off},
			runners:  []Runner{{ID: 7, Name: "capsulor-capsule-1-handle-a", InOrganization: true}},
		},
		{
			name:     "runner inscrit hors de l'organisation : ne pas y toucher (R5)",
			capsules: []Capsule{off},
			runners:  []Runner{{ID: 7, Name: "capsulor-capsule-1-handle-a", Ephemeral: true}},
		},
		{
			name:     "le nom d'une capsule commence comme celui d'une autre, allumée : garder le runner",
			capsules: []Capsule{off, {Name: "capsule-1-bis", PoweredOn: true, Handle: "handle-b"}},
			runners:  []Runner{{ID: 7, Name: "capsulor-capsule-1-bis-handle-b", Ephemeral: true, InOrganization: true}},
		},
		{
			name:     "plusieurs runners : supprimer chaque oublié, et lui seul",
			capsules: []Capsule{off, {Name: "capsule-2", PoweredOn: true, Handle: "handle-b"}},
			runners: []Runner{
				ours,
				{ID: 8, Name: "capsulor-capsule-2-handle-b", Ephemeral: true, InOrganization: true},
				{ID: 9, Name: "capsulor-capsule-1-handle-c", Ephemeral: true, InOrganization: true},
			},
			want: []int64{7, 9},
		},
		{
			name:          "Forgejo muet : ne rien supprimer d'après une ancienne liste (R7)",
			forgejoSilent: true,
			capsules:      []Capsule{off},
			runners:       []Runner{ours},
		},
		{
			name:          "Proxmox muet : ne rien supprimer (R7)",
			proxmoxSilent: true,
			capsules:      []Capsule{off},
			runners:       []Runner{ours},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			observation := Observation{
				ForgejoOK: !test.forgejoSilent,
				ProxmoxOK: !test.proxmoxSilent,
				Capsules:  test.capsules,
				Runners:   test.runners,
			}
			got := Decide(config, observation).OrphanRunners
			if !slices.Equal(got, test.want) {
				t.Errorf("obtenu %v, attendu %v", got, test.want)
			}
		})
	}
}
