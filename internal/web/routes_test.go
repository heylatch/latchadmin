package web

import (
	"encoding/json"
	"testing"

	"github.com/heylatch/latchadmin/internal/store"
)

func TestCleanRestarts(t *testing.T) {
	// Older clients send plain times; new ones send weekdays.
	var in []store.Restart
	if err := json.Unmarshal([]byte(`["16:00",{"at":"04:00","days":[5,1,1]},{"at":"08:00","days":[0,1,2,3,4,5,6]},"16:00"]`), &in); err != nil {
		t.Fatal(err)
	}
	out, err := cleanRestarts(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 3 || out[0].At != "04:00" || len(out[0].Days) != 2 || out[0].Days[0] != 1 || out[1].At != "08:00" || out[1].Days != nil || out[2].At != "16:00" {
		t.Fatalf("out = %+v", out)
	}
	for _, bad := range []string{`[{"at":"24:00"}]`, `[{"at":"04:00","days":[7]}]`, `[{"at":"04:00","days":[-1]}]`} {
		var in []store.Restart
		if err := json.Unmarshal([]byte(bad), &in); err != nil {
			t.Fatal(err)
		}
		if _, err := cleanRestarts(in); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}

func TestCleanAlertRule(t *testing.T) {
	exists := func(id string) bool { return id == "a" || id == "b" }
	r, err := cleanAlertRule(store.AlertRule{Kind: store.AlertServerCPU, Enabled: true, Threshold: 150, Minutes: 5, Servers: []string{"a", "gone", "a", "b"}}, exists)
	if err != nil || len(r.Servers) != 2 || r.Servers[0] != "a" || r.Servers[1] != "b" {
		t.Fatalf("got %+v, %v", r, err)
	}
	// Machine-wide rules drop a server list.
	if r, err := cleanAlertRule(store.AlertRule{Kind: store.AlertHostMem, Threshold: 90, Servers: []string{"a"}}, exists); err != nil || r.Servers != nil {
		t.Fatalf("host rule %+v, %v", r, err)
	}
	bad := []store.AlertRule{
		{Kind: "nope", Threshold: 1},
		{Kind: store.AlertServerCPU, Threshold: 5, Minutes: 5},
		{Kind: store.AlertServerCPU, Threshold: 90, Minutes: 0}, // CPU needs at least a minute
		{Kind: store.AlertHostMem, Threshold: 100},
		{Kind: store.AlertDiskFree, Threshold: 5, Cooldown: 2},
		{Kind: store.AlertServerMem, Threshold: 4, Servers: []string{"gone"}},
	}
	for _, b := range bad {
		if _, err := cleanAlertRule(b, exists); err == nil {
			t.Errorf("%+v accepted", b)
		}
	}
}
