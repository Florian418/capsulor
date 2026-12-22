package decision

import (
	"slices"
	"testing"
	"time"
)

func TestDecideLaunches(t *testing.T) {
	config := Config{Labels: []string{"docker", "arm"}}

	free := Capsule{Name: "capsule-1", PoweredOn: false}
	busy := Capsule{Name: "capsule-1", PoweredOn: true, Handle: "handle-running"}
	otherFree := Capsule{Name: "capsule-2", PoweredOn: false}
	holdingOldest := Capsule{Name: "capsule-1", PoweredOn: true, Handle: "handle-oldest"}
	preparingOldest := Capsule{Name: "capsule-1", PoweredOn: false, Handle: "handle-oldest"}

	oldest := Attempt{ID: 1, Handle: "handle-oldest", Status: Waiting, Labels: []string{"docker"}}
	newest := Attempt{ID: 2, Handle: "handle-newest", Status: Waiting, Labels: []string{"docker"}}
	running := Attempt{ID: 3, Handle: "handle-running", Status: Running, Labels: []string{"docker"}}
	foreign := Attempt{ID: 0, Handle: "handle-foreign", Status: Waiting, Labels: []string{"windows"}}

	tests := []struct {
		name        string
		observation Observation
		want        []Launch
	}{
		{
			name:        "aucun job : rien à faire",
			observation: Observation{Capsules: []Capsule{free}},
			want:        nil,
		},
		{
			name: "un job attend, la capsule est libre : la lancer",
			observation: Observation{
				Capsules: []Capsule{free},
				Attempts: []Attempt{oldest},
			},
			want: []Launch{{Capsule: "capsule-1", Handle: "handle-oldest"}},
		},
		{
			name: "un job attend, la capsule est allumée : attendre",
			observation: Observation{
				Capsules: []Capsule{busy},
				Attempts: []Attempt{oldest},
			},
			want: nil,
		},
		{
			name: "le job est déjà en cours : ne pas le relancer",
			observation: Observation{
				Capsules: []Capsule{free},
				Attempts: []Attempt{running},
			},
			want: nil,
		},
		{
			name: "deux jobs, une capsule : le plus ancien d'abord, même listé en dernier (R11)",
			observation: Observation{
				Capsules: []Capsule{free},
				Attempts: []Attempt{newest, oldest},
			},
			want: []Launch{{Capsule: "capsule-1", Handle: "handle-oldest"}},
		},
		{
			name: "un job, deux capsules : une seule est lancée (R3)",
			observation: Observation{
				Capsules: []Capsule{free, otherFree},
				Attempts: []Attempt{oldest},
			},
			want: []Launch{{Capsule: "capsule-1", Handle: "handle-oldest"}},
		},
		{
			name: "la première capsule est allumée, la seconde est libre : lancer la seconde",
			observation: Observation{
				Capsules: []Capsule{busy, otherFree},
				Attempts: []Attempt{oldest},
			},
			want: []Launch{{Capsule: "capsule-2", Handle: "handle-oldest"}},
		},
		{
			name: "deux jobs, deux capsules : un job chacune",
			observation: Observation{
				Capsules: []Capsule{free, otherFree},
				Attempts: []Attempt{newest, oldest},
			},
			want: []Launch{
				{Capsule: "capsule-1", Handle: "handle-oldest"},
				{Capsule: "capsule-2", Handle: "handle-newest"},
			},
		},
		{
			name: "job confié mais pas encore commencé, autre capsule libre : ne pas le lancer deux fois (R3)",
			observation: Observation{
				Capsules: []Capsule{holdingOldest, otherFree},
				Attempts: []Attempt{oldest},
			},
			want: nil,
		},
		{
			name: "le plus ancien est déjà confié : lancer le suivant",
			observation: Observation{
				Capsules: []Capsule{holdingOldest, otherFree},
				Attempts: []Attempt{newest, oldest},
			},
			want: []Launch{{Capsule: "capsule-2", Handle: "handle-newest"}},
		},
		{
			name: "capsule encore éteinte mais en préparation : elle n'est pas libre",
			observation: Observation{
				Capsules: []Capsule{preparingOldest},
				Attempts: []Attempt{newest, oldest},
			},
			want: nil,
		},
		{
			name: "capsule allumée sans occupant connu : elle n'est pas libre",
			observation: Observation{
				Capsules: []Capsule{{Name: "capsule-1", PoweredOn: true}},
				Attempts: []Attempt{oldest},
			},
			want: nil,
		},
		{
			name: "label inconnu, même plus ancien : l'ignorer et servir le suivant (R4)",
			observation: Observation{
				Capsules: []Capsule{free},
				Attempts: []Attempt{newest, foreign},
			},
			want: []Launch{{Capsule: "capsule-1", Handle: "handle-newest"}},
		},
		{
			name: "un seul des deux labels est connu : ignorer le job (R4)",
			observation: Observation{
				Capsules: []Capsule{free},
				Attempts: []Attempt{{ID: 1, Handle: "h", Status: Waiting, Labels: []string{"docker", "windows"}}},
			},
			want: nil,
		},
		{
			name: "les deux labels sont connus : prendre le job (R4)",
			observation: Observation{
				Capsules: []Capsule{free},
				Attempts: []Attempt{{ID: 1, Handle: "h", Status: Waiting, Labels: []string{"arm", "docker"}}},
			},
			want: []Launch{{Capsule: "capsule-1", Handle: "h"}},
		},
		{
			name: "aucun label : le job ne nous est pas destiné, l'ignorer (R4)",
			observation: Observation{
				Capsules: []Capsule{free},
				Attempts: []Attempt{{ID: 1, Handle: "h", Status: Waiting}},
			},
			want: nil,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			test.observation.ForgejoOK = true
			test.observation.ProxmoxOK = true
			got := Decide(config, test.observation).Launches
			if !slices.Equal(got, test.want) {
				t.Errorf("obtenu %v, attendu %v", got, test.want)
			}
		})
	}
}

func TestDecideStops(t *testing.T) {
	config := Config{
		Labels:         []string{"docker"},
		MaxStartup:     3 * time.Minute,
		MaxWait:        10 * time.Minute,
		MaxJobDuration: 2 * time.Hour,
		MaxShutdown:    2 * time.Minute,
	}
	attempts := []Attempt{
		{ID: 1, Handle: "handle-waiting", Status: Waiting, Labels: []string{"docker"}},
		{ID: 2, Handle: "handle-running", Status: Running, Labels: []string{"docker"}},
	}

	tests := []struct {
		name    string
		capsule Capsule
		want    []Stop
	}{
		{
			name:    "capsule éteinte : rien à arrêter",
			capsule: Capsule{Name: "capsule-1"},
			want:    nil,
		},
		{
			name:    "capsule allumée sans occupant : l'arrêter (R6)",
			capsule: Capsule{Name: "capsule-1", PoweredOn: true, Uptime: time.Second},
			want:    []Stop{{Capsule: "capsule-1", Reason: NoOccupant}},
		},
		{
			name:    "capsule éteinte en préparation : ne pas l'arrêter",
			capsule: Capsule{Name: "capsule-1", Handle: "handle-waiting"},
			want:    nil,
		},
		{
			name:    "job en attente depuis moins de 10 minutes : patienter",
			capsule: Capsule{Name: "capsule-1", PoweredOn: true, Handle: "handle-waiting", Uptime: 11 * time.Minute, SinceDeposit: 10*time.Minute - time.Second},
			want:    nil,
		},
		{
			name:    "job en attente depuis 10 minutes : l'arrêter (P3)",
			capsule: Capsule{Name: "capsule-1", PoweredOn: true, Handle: "handle-waiting", Uptime: 11 * time.Minute, SinceDeposit: 10 * time.Minute},
			want:    []Stop{{Capsule: "capsule-1", Reason: NeverStarted}},
		},
		{
			name:    "job en cours depuis plus de 10 minutes : le laisser travailler",
			capsule: Capsule{Name: "capsule-1", PoweredOn: true, Handle: "handle-running", Uptime: 2*time.Hour - time.Second, SinceDeposit: 2*time.Hour - 15*time.Second},
			want:    nil,
		},
		{
			name:    "capsule allumée depuis 2 heures : l'arrêter (P4)",
			capsule: Capsule{Name: "capsule-1", PoweredOn: true, Handle: "handle-running", Uptime: 2 * time.Hour, SinceDeposit: 2*time.Hour - 14*time.Second},
			want:    []Stop{{Capsule: "capsule-1", Reason: TooLong}},
		},
		{
			name:    "la VM démarre depuis moins de 3 minutes : patienter",
			capsule: Capsule{Name: "capsule-1", PoweredOn: true, Handle: "handle-waiting", Uptime: 3*time.Minute - time.Second},
			want:    nil,
		},
		{
			name:    "toujours pas de jeton déposé après 3 minutes : l'arrêter (P2)",
			capsule: Capsule{Name: "capsule-1", PoweredOn: true, Handle: "handle-waiting", Uptime: 3 * time.Minute},
			want:    []Stop{{Capsule: "capsule-1", Reason: StartupFailed}},
		},
		{
			name:    "job en cours, dépôt oublié après un redémarrage de Capsulor : le laisser travailler",
			capsule: Capsule{Name: "capsule-1", PoweredOn: true, Handle: "handle-running", Uptime: time.Hour},
			want:    nil,
		},
		{
			name:    "capsule retrouvée après un redémarrage, job en attente au premier passage : patienter (P6)",
			capsule: Capsule{Name: "capsule-1", PoweredOn: true, Handle: "handle-waiting", Uptime: time.Hour, RecoveredCycles: 1},
			want:    nil,
		},
		{
			name:    "capsule retrouvée après un redémarrage, job en attente deux passages de suite : l'arrêter (P6)",
			capsule: Capsule{Name: "capsule-1", PoweredOn: true, Handle: "handle-waiting", Uptime: time.Minute, RecoveredCycles: 2},
			want:    []Stop{{Capsule: "capsule-1", Reason: Interrupted}},
		},
		{
			name:    "capsule retrouvée après un redémarrage, job en cours : le laisser travailler (P6)",
			capsule: Capsule{Name: "capsule-1", PoweredOn: true, Handle: "handle-running", Uptime: time.Hour, RecoveredCycles: 2},
			want:    nil,
		},
		{
			name:    "Forgejo dit « en cours », le chronomètre de fin dit le contraire : croire Forgejo",
			capsule: Capsule{Name: "capsule-1", PoweredOn: true, Handle: "handle-running", Uptime: time.Hour, SinceFinished: 2 * time.Minute},
			want:    nil,
		},
		{
			name:    "job fini depuis moins de 2 minutes : laisser la VM s'éteindre seule",
			capsule: Capsule{Name: "capsule-1", PoweredOn: true, Handle: "handle-finished", Uptime: time.Hour, SinceFinished: 2*time.Minute - time.Second},
			want:    nil,
		},
		{
			name:    "job fini depuis 2 minutes, VM encore allumée : l'arrêter (P5)",
			capsule: Capsule{Name: "capsule-1", PoweredOn: true, Handle: "handle-finished", Uptime: time.Hour, SinceFinished: 2 * time.Minute},
			want:    []Stop{{Capsule: "capsule-1", Reason: NotShutDown}},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			observation := Observation{ForgejoOK: true, ProxmoxOK: true, Attempts: attempts, Capsules: []Capsule{test.capsule}}
			got := Decide(config, observation).Stops
			if !slices.Equal(got, test.want) {
				t.Errorf("obtenu %v, attendu %v", got, test.want)
			}
		})
	}
}

func TestDecideStopsEachCapsule(t *testing.T) {
	observation := Observation{ForgejoOK: true, ProxmoxOK: true, Capsules: []Capsule{
		{Name: "capsule-1"},
		{Name: "capsule-2", PoweredOn: true},
		{Name: "capsule-3", PoweredOn: true},
	}}
	want := []Stop{
		{Capsule: "capsule-2", Reason: NoOccupant},
		{Capsule: "capsule-3", Reason: NoOccupant},
	}

	got := Decide(Config{MaxJobDuration: time.Hour}, observation).Stops
	if !slices.Equal(got, want) {
		t.Errorf("obtenu %v, attendu %v", got, want)
	}
}

func TestDecideWithoutAnswer(t *testing.T) {
	config := Config{
		Labels:         []string{"docker"},
		MaxStartup:     3 * time.Minute,
		MaxWait:        10 * time.Minute,
		MaxJobDuration: 2 * time.Hour,
		MaxShutdown:    2 * time.Minute,
	}
	waiting := []Attempt{{ID: 1, Handle: "handle-waiting", Status: Waiting, Labels: []string{"docker"}}}
	free := Capsule{Name: "capsule-1"}
	noOccupant := Capsule{Name: "capsule-1", PoweredOn: true, Uptime: time.Minute}
	looksFinished := Capsule{Name: "capsule-1", PoweredOn: true, Handle: "handle-running", Uptime: time.Hour, SinceFinished: time.Hour}
	tooLong := Capsule{Name: "capsule-1", PoweredOn: true, Handle: "handle-running", Uptime: 2 * time.Hour}

	tests := []struct {
		name        string
		observation Observation
		wantStops   []Stop
	}{
		{
			name:        "Forgejo muet : ne rien lancer, même avec une ancienne liste (R7)",
			observation: Observation{ProxmoxOK: true, Attempts: waiting, Capsules: []Capsule{free}},
		},
		{
			name:        "Forgejo muet, le job semble fini : ne pas arrêter la capsule (R7)",
			observation: Observation{ProxmoxOK: true, Capsules: []Capsule{looksFinished}},
		},
		{
			name:        "Forgejo muet, occupant inconnu : ne pas arrêter la capsule (R7)",
			observation: Observation{ProxmoxOK: true, Capsules: []Capsule{noOccupant}},
		},
		{
			name:        "Forgejo muet, capsule allumée depuis 2 heures : l'arrêter quand même (P4)",
			observation: Observation{ProxmoxOK: true, Capsules: []Capsule{tooLong}},
			wantStops:   []Stop{{Capsule: "capsule-1", Reason: TooLong}},
		},
		{
			name:        "Proxmox muet : ne rien lancer (R7)",
			observation: Observation{ForgejoOK: true, Attempts: waiting, Capsules: []Capsule{free}},
		},
		{
			name:        "Proxmox muet : ne rien arrêter (R7)",
			observation: Observation{ForgejoOK: true, Capsules: []Capsule{tooLong}},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := Decide(config, test.observation)
			if len(got.Launches) != 0 {
				t.Errorf("lancements obtenus %v, aucun attendu", got.Launches)
			}
			if !slices.Equal(got.Stops, test.wantStops) {
				t.Errorf("arrêts obtenus %v, attendus %v", got.Stops, test.wantStops)
			}
		})
	}
}
