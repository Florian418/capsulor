package cycle

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Florian418/capsulor/internal/decision"
	"github.com/Florian418/capsulor/internal/proxmox"
)

// ourRunner is a runner as Capsulor creates them.
func ourRunner(id int64, name string) decision.Runner {
	return decision.Runner{ID: id, Name: name, Ephemeral: true, InOrganization: true}
}

func TestObserveCapsules(t *testing.T) {
	on := proxmox.State{PoweredOn: true, Uptime: time.Minute}

	tests := []struct {
		name     string
		capsules []Capsule
		states   map[int]proxmox.State
		runners  []decision.Runner
		want     []decision.Capsule
	}{
		{
			name:     "capsule off",
			capsules: []Capsule{capsule1},
			states:   map[int]proxmox.State{134: {}},
			want:     []decision.Capsule{{Name: "capsule-1"}},
		},
		{
			name:     "capsule on: its runner gives the occupant",
			capsules: []Capsule{capsule1},
			states:   map[int]proxmox.State{134: on},
			runners:  []decision.Runner{ourRunner(7, "capsulor-capsule-1-handle-a")},
			want:     []decision.Capsule{{Name: "capsule-1", PoweredOn: true, Uptime: time.Minute, Handle: "handle-a"}},
		},
		{
			name:     "capsule on without a runner: no occupant",
			capsules: []Capsule{capsule1},
			states:   map[int]proxmox.State{134: on},
			want:     []decision.Capsule{{Name: "capsule-1", PoweredOn: true, Uptime: time.Minute}},
		},
		{
			name:     "capsule off, orphan runner: it has no occupant",
			capsules: []Capsule{capsule1},
			states:   map[int]proxmox.State{134: {}},
			runners:  []decision.Runner{ourRunner(7, "capsulor-capsule-1-handle-a")},
			want:     []decision.Capsule{{Name: "capsule-1"}},
		},
		{
			name:     "two runners for the capsule: the last one created is the occupant",
			capsules: []Capsule{capsule1},
			states:   map[int]proxmox.State{134: on},
			runners: []decision.Runner{
				ourRunner(7, "capsulor-capsule-1-old"),
				ourRunner(9, "capsulor-capsule-1-recent"),
				ourRunner(8, "capsulor-capsule-1-middle"),
			},
			want: []decision.Capsule{{Name: "capsule-1", PoweredOn: true, Uptime: time.Minute, Handle: "recent"}},
		},
		{
			name:     "similar capsule names: each has its own occupant",
			capsules: []Capsule{capsule1, capsule1Bis},
			states:   map[int]proxmox.State{134: on, 135: on},
			runners: []decision.Runner{
				ourRunner(7, "capsulor-capsule-1-handle-a"),
				ourRunner(8, "capsulor-capsule-1-bis-handle-b"),
			},
			want: []decision.Capsule{
				{Name: "capsule-1", PoweredOn: true, Uptime: time.Minute, Handle: "handle-a"},
				{Name: "capsule-1-bis", PoweredOn: true, Uptime: time.Minute, Handle: "handle-b"},
			},
		},
		{
			name:     "the same capsules, configured in the other order",
			capsules: []Capsule{capsule1Bis, capsule1},
			states:   map[int]proxmox.State{134: on, 135: {}},
			runners: []decision.Runner{
				ourRunner(7, "capsulor-capsule-1-handle-a"),
				ourRunner(8, "capsulor-capsule-1-bis-handle-b"),
			},
			want: []decision.Capsule{
				{Name: "capsule-1-bis"},
				{Name: "capsule-1", PoweredOn: true, Uptime: time.Minute, Handle: "handle-a"},
			},
		},
		{
			name:     "permanent runner or outside the organization, with our name: ignore them",
			capsules: []Capsule{capsule1},
			states:   map[int]proxmox.State{134: on},
			runners: []decision.Runner{
				{ID: 7, Name: "capsulor-capsule-1-handle-a", InOrganization: true},
				{ID: 8, Name: "capsulor-capsule-1-handle-b", Ephemeral: true},
			},
			want: []decision.Capsule{{Name: "capsule-1", PoweredOn: true, Uptime: time.Minute}},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			cycle := newTestCycle(&fakeForge{runners: test.runners}, &fakeHypervisor{states: test.states}, test.capsules)
			got, err := cycle.observe(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got.Capsules, test.want) {
				t.Errorf("got %+v, want %+v", got.Capsules, test.want)
			}
		})
	}
}

func TestObserveAnswers(t *testing.T) {
	attempts := []decision.Attempt{{ID: 1, Handle: "handle-a", Status: decision.Waiting}}
	runners := []decision.Runner{ourRunner(7, "capsulor-capsule-1-handle-a")}
	silent := errors.New("Forgejo silent")
	off := map[int]proxmox.State{134: {}, 135: {}}
	bothOff := []decision.Capsule{{Name: "capsule-1"}, {Name: "capsule-1-bis"}}

	tests := []struct {
		name      string
		forge     fakeForge
		states    map[int]proxmox.State
		want      decision.Observation
		wantError string
	}{
		{
			name:   "everyone answers",
			forge:  fakeForge{attempts: attempts, runners: runners},
			states: off,
			want:   decision.Observation{ForgejoOK: true, ProxmoxOK: true, Attempts: attempts, Runners: runners, Capsules: bothOff},
		},
		{
			name:      "error in the list of jobs: Forgejo is silent, nothing is kept from it (R7)",
			forge:     fakeForge{attempts: attempts, runners: runners, attemptsErr: silent},
			states:    off,
			want:      decision.Observation{ProxmoxOK: true, Capsules: bothOff},
			wantError: "Forgejo silent",
		},
		{
			name:      "error in the list of runners: Forgejo is silent, nothing is kept from it (R7)",
			forge:     fakeForge{attempts: attempts, runners: runners, runnersErr: silent},
			states:    off,
			want:      decision.Observation{ProxmoxOK: true, Capsules: bothOff},
			wantError: "Forgejo silent",
		},
		{
			name:      "a single unreadable VM: Proxmox is silent, no capsule is kept (R7)",
			forge:     fakeForge{attempts: attempts, runners: runners},
			states:    map[int]proxmox.State{134: {}},
			want:      decision.Observation{ForgejoOK: true, Attempts: attempts, Runners: runners},
			wantError: "VM silent",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			cycle := newTestCycle(&test.forge, &fakeHypervisor{states: test.states}, []Capsule{capsule1, capsule1Bis})
			got, err := cycle.observe(context.Background())
			if !reflect.DeepEqual(got, test.want) {
				t.Errorf("got %+v, want %+v", got, test.want)
			}
			if test.wantError == "" && err != nil {
				t.Errorf("unexpected error: %v", err)
			}
			if test.wantError != "" && (err == nil || !strings.Contains(err.Error(), test.wantError)) {
				t.Errorf("error %v, want %q", err, test.wantError)
			}
		})
	}
}

func TestObserveReportsBothFailures(t *testing.T) {
	forge := &fakeForge{attemptsErr: errors.New("Forgejo silent")}
	_, err := newTestCycle(forge, &fakeHypervisor{}, []Capsule{capsule1}).observe(context.Background())
	if err == nil || !strings.Contains(err.Error(), "Forgejo silent") || !strings.Contains(err.Error(), "VM silent") {
		t.Errorf("both outages should be reported: %v", err)
	}
}
