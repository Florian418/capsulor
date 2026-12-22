package decision

import (
	"slices"
	"testing"
)

func TestDecide(t *testing.T) {
	free := Capsule{Name: "capsule-1", PoweredOn: false}
	busy := Capsule{Name: "capsule-1", PoweredOn: true}
	otherFree := Capsule{Name: "capsule-2", PoweredOn: false}
	holdingOldest := Capsule{Name: "capsule-1", PoweredOn: true, Handle: "handle-oldest"}
	preparingOldest := Capsule{Name: "capsule-1", PoweredOn: false, Handle: "handle-oldest"}

	oldest := Attempt{ID: 1, Handle: "handle-oldest", Status: Waiting}
	newest := Attempt{ID: 2, Handle: "handle-newest", Status: Waiting}
	running := Attempt{ID: 3, Handle: "handle-running", Status: Running}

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
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := Decide(test.observation)
			if !slices.Equal(got, test.want) {
				t.Errorf("obtenu %v, attendu %v", got, test.want)
			}
		})
	}
}
