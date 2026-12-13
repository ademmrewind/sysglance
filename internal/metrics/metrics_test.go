package metrics

import (
	"context"
	"testing"
	"time"
)

func TestRates(t *testing.T) {
	rx, tx := Rates(1000, 500, 3000, 1500, 2*time.Second)
	if rx != 1000 || tx != 500 {
		t.Fatalf("got %v %v", rx, tx)
	}
	// Counter reset (interface restarted) must not produce a huge number.
	if rx, _ := Rates(5000, 0, 100, 0, time.Second); rx != 0 {
		t.Fatalf("reset gave %v", rx)
	}
	if rx, tx := Rates(0, 0, 10, 10, 0); rx != 0 || tx != 0 {
		t.Fatal("zero elapsed must give zero")
	}
}

func TestIsExposed(t *testing.T) {
	cases := map[string]bool{
		"0.0.0.0": true, "::": true, "192.168.1.10": true, "[::]": true, "*": true,
		"127.0.0.1": false, "127.0.0.53": false, "::1": false,
	}
	for ip, want := range cases {
		if got := IsExposed(ip); got != want {
			t.Errorf("IsExposed(%q) = %v, want %v", ip, got, want)
		}
	}
}

func TestSortListenersExposedFirst(t *testing.T) {
	ls := []Listener{
		{Port: 5432, Address: "127.0.0.1"},
		{Port: 443, Address: "0.0.0.0", Exposed: true},
		{Port: 22, Address: "0.0.0.0", Exposed: true},
		{Port: 53, Address: "127.0.0.53"},
	}
	SortListeners(ls)
	got := []uint32{ls[0].Port, ls[1].Port, ls[2].Port, ls[3].Port}
	want := []uint32{22, 443, 53, 5432}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order %v, want %v", got, want)
		}
	}
}

// TestCollectRealMachine is a smoke test against the machine running it.
func TestCollectRealMachine(t *testing.T) {
	c := NewCollector()
	ctx := context.Background()
	c.Collect(ctx)
	s := c.Collect(ctx)
	if s.Host.Cores < 1 || s.Memory.Total == 0 {
		t.Fatalf("implausible snapshot: %+v", s.Host)
	}
	if len(s.CPU.PerCore) == 0 {
		t.Fatal("no per-core CPU values")
	}
	if len(s.Processes) == 0 {
		t.Fatal("no processes")
	}
	for _, p := range s.CPU.PerCore {
		if p < 0 || p > 100.0001 {
			t.Fatalf("CPU percent out of range: %v", p)
		}
	}
}
