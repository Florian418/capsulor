package cycle

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"capsulor/internal/decision"
	"capsulor/internal/proxmox"
)

type fakeForge struct {
	attempts    []decision.Attempt
	runners     []decision.Runner
	attemptsErr error
	runnersErr  error
}

func (f *fakeForge) Attempts(context.Context) ([]decision.Attempt, error) {
	return f.attempts, f.attemptsErr
}

func (f *fakeForge) Runners(context.Context) ([]decision.Runner, error) {
	return f.runners, f.runnersErr
}

type fakeHypervisor struct {
	states map[int]proxmox.State // une VM absente de la liste donne une erreur
}

func (f *fakeHypervisor) State(_ context.Context, vmid int) (proxmox.State, error) {
	state, exists := f.states[vmid]
	if !exists {
		return proxmox.State{}, errors.New("VM muette")
	}
	return state, nil
}

var (
	capsule1    = Capsule{Name: "capsule-1", VMID: 134, Snapshot: "propre"}
	capsule1Bis = Capsule{Name: "capsule-1-bis", VMID: 135, Snapshot: "propre"}
)

// ourRunner est un runner tel que Capsulor les crée.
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
			name:     "capsule éteinte",
			capsules: []Capsule{capsule1},
			states:   map[int]proxmox.State{134: {}},
			want:     []decision.Capsule{{Name: "capsule-1"}},
		},
		{
			name:     "capsule allumée : son runner donne l'occupant",
			capsules: []Capsule{capsule1},
			states:   map[int]proxmox.State{134: on},
			runners:  []decision.Runner{ourRunner(7, "capsulor-capsule-1-handle-a")},
			want:     []decision.Capsule{{Name: "capsule-1", PoweredOn: true, Uptime: time.Minute, Handle: "handle-a"}},
		},
		{
			name:     "capsule allumée sans runner : aucun occupant",
			capsules: []Capsule{capsule1},
			states:   map[int]proxmox.State{134: on},
			want:     []decision.Capsule{{Name: "capsule-1", PoweredOn: true, Uptime: time.Minute}},
		},
		{
			name:     "capsule éteinte, runner oublié : elle n'a pas d'occupant",
			capsules: []Capsule{capsule1},
			states:   map[int]proxmox.State{134: {}},
			runners:  []decision.Runner{ourRunner(7, "capsulor-capsule-1-handle-a")},
			want:     []decision.Capsule{{Name: "capsule-1"}},
		},
		{
			name:     "deux runners pour la capsule : le dernier créé est l'occupant",
			capsules: []Capsule{capsule1},
			states:   map[int]proxmox.State{134: on},
			runners: []decision.Runner{
				ourRunner(7, "capsulor-capsule-1-ancien"),
				ourRunner(9, "capsulor-capsule-1-recent"),
				ourRunner(8, "capsulor-capsule-1-milieu"),
			},
			want: []decision.Capsule{{Name: "capsule-1", PoweredOn: true, Uptime: time.Minute, Handle: "recent"}},
		},
		{
			name:     "noms de capsules qui se ressemblent : chacune son occupant",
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
			name:     "les mêmes capsules, configurées dans l'autre ordre",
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
			name:     "runners permanent ou hors de l'organisation, avec notre nom : les ignorer",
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
			cycle := New(&fakeForge{runners: test.runners}, &fakeHypervisor{states: test.states}, test.capsules)
			got, err := cycle.observe(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got.Capsules, test.want) {
				t.Errorf("obtenu %+v, attendu %+v", got.Capsules, test.want)
			}
		})
	}
}

func TestObserveAnswers(t *testing.T) {
	attempts := []decision.Attempt{{ID: 1, Handle: "handle-a", Status: decision.Waiting}}
	runners := []decision.Runner{ourRunner(7, "capsulor-capsule-1-handle-a")}
	silent := errors.New("Forgejo muet")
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
			name:   "tout répond",
			forge:  fakeForge{attempts: attempts, runners: runners},
			states: off,
			want:   decision.Observation{ForgejoOK: true, ProxmoxOK: true, Attempts: attempts, Runners: runners, Capsules: bothOff},
		},
		{
			name:      "liste des jobs en erreur : Forgejo est muet, rien n'est gardé de lui (R7)",
			forge:     fakeForge{attempts: attempts, runners: runners, attemptsErr: silent},
			states:    off,
			want:      decision.Observation{ProxmoxOK: true, Capsules: bothOff},
			wantError: "Forgejo muet",
		},
		{
			name:      "liste des runners en erreur : Forgejo est muet, rien n'est gardé de lui (R7)",
			forge:     fakeForge{attempts: attempts, runners: runners, runnersErr: silent},
			states:    off,
			want:      decision.Observation{ProxmoxOK: true, Capsules: bothOff},
			wantError: "Forgejo muet",
		},
		{
			name:      "une seule VM illisible : Proxmox est muet, aucune capsule n'est gardée (R7)",
			forge:     fakeForge{attempts: attempts, runners: runners},
			states:    map[int]proxmox.State{134: {}},
			want:      decision.Observation{ForgejoOK: true, Attempts: attempts, Runners: runners},
			wantError: "VM muette",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			cycle := New(&test.forge, &fakeHypervisor{states: test.states}, []Capsule{capsule1, capsule1Bis})
			got, err := cycle.observe(context.Background())
			if !reflect.DeepEqual(got, test.want) {
				t.Errorf("obtenu %+v, attendu %+v", got, test.want)
			}
			if test.wantError == "" && err != nil {
				t.Errorf("erreur inattendue : %v", err)
			}
			if test.wantError != "" && (err == nil || !strings.Contains(err.Error(), test.wantError)) {
				t.Errorf("erreur %v, attendu %q", err, test.wantError)
			}
		})
	}
}

func TestObserveReportsBothFailures(t *testing.T) {
	forge := &fakeForge{attemptsErr: errors.New("Forgejo muet")}
	_, err := New(forge, &fakeHypervisor{}, []Capsule{capsule1}).observe(context.Background())
	if err == nil || !strings.Contains(err.Error(), "Forgejo muet") || !strings.Contains(err.Error(), "VM muette") {
		t.Errorf("les deux pannes devraient être signalées : %v", err)
	}
}
