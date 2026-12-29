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
			name:         "no other runner: launch",
			wantLaunches: launch,
		},
		{
			name:         "another runner, no label in common: launch",
			runners:      []Runner{{Name: "other", Labels: []string{"windows"}}},
			wantLaunches: launch,
		},
		{
			name:          "another runner has one of our labels among its own: report it, launch nothing (R10)",
			runners:       []Runner{{Name: "other", Labels: []string{"windows", "docker"}}},
			wantConflicts: []string{"other"},
		},
		{
			name:         "the runner of one of our capsules has our labels: this is normal",
			runners:      []Runner{{Name: "capsulor-capsule-2-handle", Labels: []string{"docker"}}},
			wantLaunches: launch,
		},
		{
			name:          "name similar to ours, unknown capsule: report it (R10)",
			runners:       []Runner{{Name: "capsulor-elsewhere-handle", Labels: []string{"docker"}}},
			wantConflicts: []string{"capsulor-elsewhere-handle"},
		},
		{
			name: "several runners: report each foreign one, and only those (R10)",
			runners: []Runner{
				{Name: "capsulor-capsule-1-handle", Labels: []string{"docker"}},
				{Name: "other-1", Labels: []string{"docker"}},
				{Name: "other-2", Labels: []string{"arm"}},
			},
			wantConflicts: []string{"other-1", "other-2"},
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
				t.Errorf("got conflicts %v, want %v", got.Conflicts, test.wantConflicts)
			}
			if !slices.Equal(got.Launches, test.wantLaunches) {
				t.Errorf("got launches %v, want %v", got.Launches, test.wantLaunches)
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
		Runners:   []Runner{{Name: "other", Labels: []string{"docker"}}},
	}
	want := []Stop{{Capsule: "capsule-1", Reason: TooLong}}

	got := Decide(config, observation).Stops
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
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
			name:     "capsule off, its runner is still there: delete it (P7)",
			capsules: []Capsule{off},
			runners:  []Runner{ours},
			want:     []int64{7},
		},
		{
			name:     "capsule on: keep its runner",
			capsules: []Capsule{on},
			runners:  []Runner{ours},
		},
		{
			name:     "capsule seen off, but launch in progress: keep its runner",
			capsules: []Capsule{preparing},
			runners:  []Runner{ours},
		},
		{
			name:     "unknown capsule: leave it alone (R5)",
			capsules: []Capsule{off},
			runners:  []Runner{{ID: 7, Name: "capsulor-elsewhere-handle-a", Ephemeral: true, InOrganization: true}},
		},
		{
			name:     "permanent runner: leave it alone (R5)",
			capsules: []Capsule{off},
			runners:  []Runner{{ID: 7, Name: "capsulor-capsule-1-handle-a", InOrganization: true}},
		},
		{
			name:     "runner registered outside the organization: leave it alone (R5)",
			capsules: []Capsule{off},
			runners:  []Runner{{ID: 7, Name: "capsulor-capsule-1-handle-a", Ephemeral: true}},
		},
		{
			name:     "a capsule's name starts like another one's, which is on: keep the runner",
			capsules: []Capsule{off, {Name: "capsule-1-bis", PoweredOn: true, Handle: "handle-b"}},
			runners:  []Runner{{ID: 7, Name: "capsulor-capsule-1-bis-handle-b", Ephemeral: true, InOrganization: true}},
		},
		{
			name:     "several runners: delete each orphan, and only those",
			capsules: []Capsule{off, {Name: "capsule-2", PoweredOn: true, Handle: "handle-b"}},
			runners: []Runner{
				ours,
				{ID: 8, Name: "capsulor-capsule-2-handle-b", Ephemeral: true, InOrganization: true},
				{ID: 9, Name: "capsulor-capsule-1-handle-c", Ephemeral: true, InOrganization: true},
			},
			want: []int64{7, 9},
		},
		{
			name:          "Forgejo silent: delete nothing based on an old list (R7)",
			forgejoSilent: true,
			capsules:      []Capsule{off},
			runners:       []Runner{ours},
		},
		{
			name:          "Proxmox silent: delete nothing (R7)",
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
				t.Errorf("got %v, want %v", got, test.want)
			}
		})
	}
}
