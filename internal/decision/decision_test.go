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
			name:        "no job: nothing to do",
			observation: Observation{Capsules: []Capsule{free}},
			want:        nil,
		},
		{
			name: "a job is waiting, the capsule is free: launch it",
			observation: Observation{
				Capsules: []Capsule{free},
				Attempts: []Attempt{oldest},
			},
			want: []Launch{{Capsule: "capsule-1", Handle: "handle-oldest"}},
		},
		{
			name: "a job is waiting, the capsule is on: wait",
			observation: Observation{
				Capsules: []Capsule{busy},
				Attempts: []Attempt{oldest},
			},
			want: nil,
		},
		{
			name: "the job is already running: do not relaunch it",
			observation: Observation{
				Capsules: []Capsule{free},
				Attempts: []Attempt{running},
			},
			want: nil,
		},
		{
			name: "two jobs, one capsule: the oldest first, even if listed last (R11)",
			observation: Observation{
				Capsules: []Capsule{free},
				Attempts: []Attempt{newest, oldest},
			},
			want: []Launch{{Capsule: "capsule-1", Handle: "handle-oldest"}},
		},
		{
			name: "one job, two capsules: only one is launched (R3)",
			observation: Observation{
				Capsules: []Capsule{free, otherFree},
				Attempts: []Attempt{oldest},
			},
			want: []Launch{{Capsule: "capsule-1", Handle: "handle-oldest"}},
		},
		{
			name: "the first capsule is on, the second is free: launch the second",
			observation: Observation{
				Capsules: []Capsule{busy, otherFree},
				Attempts: []Attempt{oldest},
			},
			want: []Launch{{Capsule: "capsule-2", Handle: "handle-oldest"}},
		},
		{
			name: "two jobs, two capsules: one job each",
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
			name: "job handed over but not started yet, other capsule free: do not launch it twice (R3)",
			observation: Observation{
				Capsules: []Capsule{holdingOldest, otherFree},
				Attempts: []Attempt{oldest},
			},
			want: nil,
		},
		{
			name: "the oldest is already handed over: launch the next one",
			observation: Observation{
				Capsules: []Capsule{holdingOldest, otherFree},
				Attempts: []Attempt{newest, oldest},
			},
			want: []Launch{{Capsule: "capsule-2", Handle: "handle-newest"}},
		},
		{
			name: "capsule still off but being prepared: it is not free",
			observation: Observation{
				Capsules: []Capsule{preparingOldest},
				Attempts: []Attempt{newest, oldest},
			},
			want: nil,
		},
		{
			name: "capsule on without a known occupant: it is not free",
			observation: Observation{
				Capsules: []Capsule{{Name: "capsule-1", PoweredOn: true}},
				Attempts: []Attempt{oldest},
			},
			want: nil,
		},
		{
			name: "unknown label, even if older: ignore it and serve the next one (R4)",
			observation: Observation{
				Capsules: []Capsule{free},
				Attempts: []Attempt{newest, foreign},
			},
			want: []Launch{{Capsule: "capsule-1", Handle: "handle-newest"}},
		},
		{
			name: "only one of the two labels is known: ignore the job (R4)",
			observation: Observation{
				Capsules: []Capsule{free},
				Attempts: []Attempt{{ID: 1, Handle: "h", Status: Waiting, Labels: []string{"docker", "windows"}}},
			},
			want: nil,
		},
		{
			name: "both labels are known: take the job (R4)",
			observation: Observation{
				Capsules: []Capsule{free},
				Attempts: []Attempt{{ID: 1, Handle: "h", Status: Waiting, Labels: []string{"arm", "docker"}}},
			},
			want: []Launch{{Capsule: "capsule-1", Handle: "h"}},
		},
		{
			name: "no label: the job is not meant for us, ignore it (R4)",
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
				t.Errorf("got %v, want %v", got, test.want)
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
			name:    "capsule off: nothing to stop",
			capsule: Capsule{Name: "capsule-1"},
			want:    nil,
		},
		{
			name:    "capsule on without an occupant: stop it (R6)",
			capsule: Capsule{Name: "capsule-1", PoweredOn: true, Uptime: time.Second},
			want:    []Stop{{Capsule: "capsule-1", Reason: NoOccupant}},
		},
		{
			name:    "capsule off and being prepared: do not stop it",
			capsule: Capsule{Name: "capsule-1", Handle: "handle-waiting"},
			want:    nil,
		},
		{
			name:    "job waiting for less than 10 minutes: be patient",
			capsule: Capsule{Name: "capsule-1", PoweredOn: true, Handle: "handle-waiting", Uptime: 11 * time.Minute, SinceDeposit: 10*time.Minute - time.Second},
			want:    nil,
		},
		{
			name:    "job waiting for 10 minutes: stop it (P3)",
			capsule: Capsule{Name: "capsule-1", PoweredOn: true, Handle: "handle-waiting", Uptime: 11 * time.Minute, SinceDeposit: 10 * time.Minute},
			want:    []Stop{{Capsule: "capsule-1", Reason: NeverStarted}},
		},
		{
			name:    "job running for more than 10 minutes: let it work",
			capsule: Capsule{Name: "capsule-1", PoweredOn: true, Handle: "handle-running", Uptime: 2*time.Hour - time.Second, SinceDeposit: 2*time.Hour - 15*time.Second},
			want:    nil,
		},
		{
			name:    "capsule on for 2 hours: stop it (P4)",
			capsule: Capsule{Name: "capsule-1", PoweredOn: true, Handle: "handle-running", Uptime: 2 * time.Hour, SinceDeposit: 2*time.Hour - 14*time.Second},
			want:    []Stop{{Capsule: "capsule-1", Reason: TooLong}},
		},
		{
			name:    "the VM has been booting for less than 3 minutes: be patient",
			capsule: Capsule{Name: "capsule-1", PoweredOn: true, Handle: "handle-waiting", Uptime: 3*time.Minute - time.Second},
			want:    nil,
		},
		{
			name:    "still no token deposited after 3 minutes: stop it (P2)",
			capsule: Capsule{Name: "capsule-1", PoweredOn: true, Handle: "handle-waiting", Uptime: 3 * time.Minute},
			want:    []Stop{{Capsule: "capsule-1", Reason: StartupFailed}},
		},
		{
			name:    "job running, deposit forgotten after a Capsulor restart: let it work",
			capsule: Capsule{Name: "capsule-1", PoweredOn: true, Handle: "handle-running", Uptime: time.Hour},
			want:    nil,
		},
		{
			name:    "capsule found after a restart, job waiting on the first cycle: be patient (P6)",
			capsule: Capsule{Name: "capsule-1", PoweredOn: true, Handle: "handle-waiting", Uptime: time.Hour, RecoveredCycles: 1},
			want:    nil,
		},
		{
			name:    "capsule found after a restart, job waiting two cycles in a row: stop it (P6)",
			capsule: Capsule{Name: "capsule-1", PoweredOn: true, Handle: "handle-waiting", Uptime: time.Minute, RecoveredCycles: 2},
			want:    []Stop{{Capsule: "capsule-1", Reason: Interrupted}},
		},
		{
			name:    "capsule found after a restart, job running: let it work (P6)",
			capsule: Capsule{Name: "capsule-1", PoweredOn: true, Handle: "handle-running", Uptime: time.Hour, RecoveredCycles: 2},
			want:    nil,
		},
		{
			name:    "Forgejo says running, the finish timer says otherwise: believe Forgejo",
			capsule: Capsule{Name: "capsule-1", PoweredOn: true, Handle: "handle-running", Uptime: time.Hour, SinceFinished: 2 * time.Minute},
			want:    nil,
		},
		{
			name:    "job finished for less than 2 minutes: let the VM power off by itself",
			capsule: Capsule{Name: "capsule-1", PoweredOn: true, Handle: "handle-finished", Uptime: time.Hour, SinceFinished: 2*time.Minute - time.Second},
			want:    nil,
		},
		{
			name:    "job finished for 2 minutes, VM still on: stop it (P5)",
			capsule: Capsule{Name: "capsule-1", PoweredOn: true, Handle: "handle-finished", Uptime: time.Hour, SinceFinished: 2 * time.Minute},
			want:    []Stop{{Capsule: "capsule-1", Reason: NotShutDown}},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			observation := Observation{ForgejoOK: true, ProxmoxOK: true, Attempts: attempts, Capsules: []Capsule{test.capsule}}
			got := Decide(config, observation).Stops
			if !slices.Equal(got, test.want) {
				t.Errorf("got %v, want %v", got, test.want)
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
		t.Errorf("got %v, want %v", got, want)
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
			name:        "Forgejo silent: launch nothing, even with an old list (R7)",
			observation: Observation{ProxmoxOK: true, Attempts: waiting, Capsules: []Capsule{free}},
		},
		{
			name:        "Forgejo silent, the job seems finished: do not stop the capsule (R7)",
			observation: Observation{ProxmoxOK: true, Capsules: []Capsule{looksFinished}},
		},
		{
			name:        "Forgejo silent, unknown occupant: do not stop the capsule (R7)",
			observation: Observation{ProxmoxOK: true, Capsules: []Capsule{noOccupant}},
		},
		{
			name:        "Forgejo silent, capsule on for 2 hours: stop it anyway (P4)",
			observation: Observation{ProxmoxOK: true, Capsules: []Capsule{tooLong}},
			wantStops:   []Stop{{Capsule: "capsule-1", Reason: TooLong}},
		},
		{
			name:        "Proxmox silent: launch nothing (R7)",
			observation: Observation{ForgejoOK: true, Attempts: waiting, Capsules: []Capsule{free}},
		},
		{
			name:        "Proxmox silent: stop nothing (R7)",
			observation: Observation{ForgejoOK: true, Capsules: []Capsule{tooLong}},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := Decide(config, test.observation)
			if len(got.Launches) != 0 {
				t.Errorf("got launches %v, want none", got.Launches)
			}
			if !slices.Equal(got.Stops, test.wantStops) {
				t.Errorf("got stops %v, want %v", got.Stops, test.wantStops)
			}
		})
	}
}
