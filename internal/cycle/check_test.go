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
		want       []string // parts expected in the error; none if all is well
	}{
		{name: "all is well", hypervisor: fakeHypervisor{states: bothOff}},
		{name: "Forgejo silent", forge: fakeForge{runnersErr: errors.New("Forgejo silent")}, hypervisor: fakeHypervisor{states: bothOff}, want: []string{"Forgejo silent"}},
		{
			name:       "missing privileges on both VMs: mention both",
			hypervisor: fakeHypervisor{states: bothOff, denied: map[int]bool{134: true, 135: true}},
			want:       []string{"privileges of VM 134", "privileges of VM 135"},
		},
		{
			name:       "missing privileges on the second VM only",
			hypervisor: fakeHypervisor{states: bothOff, denied: map[int]bool{135: true}},
			want:       []string{"privileges of VM 135"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			log := &journal{}
			test.forge.journal, test.hypervisor.journal = log, log
			err := newTestCycle(&test.forge, &test.hypervisor, []Capsule{capsule1, capsule1Bis}).Check(context.Background())
			if (err != nil) != (len(test.want) > 0) {
				t.Errorf("error %v, want %q", err, test.want)
			}
			for _, want := range test.want {
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Errorf("%q missing from the error: %v", want, err)
				}
			}
			if len(log.calls) != 0 {
				t.Errorf("the check must not change anything, got %q", log.calls)
			}
		})
	}
}
