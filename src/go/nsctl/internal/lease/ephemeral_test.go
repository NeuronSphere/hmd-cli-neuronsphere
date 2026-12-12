package lease

import (
	"context"
	"errors"
	"testing"
	"time"
)

// NERD043: an ephemeral lease is a run lease whose end, however it comes,
// stops its environment warm.

func ephemeralReq(holder string, pid int) Request {
	return Request{Holder: holder, PID: pid, TTL: time.Minute, Scope: ScopeEphemeral}
}

// Releasing an ephemeral lease -- a plain release, by its token -- stops its
// environment and frees it.
//
// Requirements: HMD_CLI_NEURONSPHERE_NERD043_SPEC004
func TestReleasingAnEphemeralLeaseStopsItsEnvironment(t *testing.T) {
	t.Parallel()
	s, _, _, st := stoppingStore(t)
	l, err := s.Acquire("eph-1", ephemeralReq("goblin", 0))
	if err != nil {
		t.Fatal(err)
	}
	if l.Scope != ScopeEphemeral || !l.StopsOnEnd() {
		t.Fatalf("lease = %+v", l)
	}
	if err := s.Release("eph-1", l.Token); err != nil {
		t.Fatalf("Release() = %v", err)
	}
	if got := st.list(); len(got) != 1 || got[0] != "eph-1" {
		t.Fatalf("stopped %v, want [eph-1]", got)
	}
	if leases, _, _ := s.List(); len(leases) != 0 {
		t.Errorf("leases after the stop: %+v", leases)
	}
}

// An ephemeral lease whose holder dies, or whose TTL lapses, stops its
// environment too.
//
// Requirements: HMD_CLI_NEURONSPHERE_NERD043_SPEC004
func TestAnEndedEphemeralLeaseStopsItsEnvironment(t *testing.T) {
	t.Parallel()
	s, now, alive, st := stoppingStore(t)
	alive[300] = true
	if _, err := s.Acquire("eph-1", ephemeralReq("goblin", 300)); err != nil {
		t.Fatal(err)
	}
	alive[300] = false
	if _, _, err := s.List(); err != nil {
		t.Fatal(err)
	}
	if got := st.list(); len(got) != 1 || got[0] != "eph-1" {
		t.Fatalf("holder died: stopped %v, want [eph-1]", got)
	}

	if _, err := s.Acquire("eph-2", ephemeralReq("goblin", 0)); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(2 * time.Minute)
	if _, _, err := s.List(); err != nil {
		t.Fatal(err)
	}
	if got := st.list(); len(got) != 2 || got[1] != "eph-2" {
		t.Fatalf("TTL lapsed: stopped %v, want eph-2 too", got)
	}
}

// A plain run lease still ends without a stop.
//
// Requirements: HMD_CLI_NEURONSPHERE_NERD043_SPEC004
func TestARunLeaseStillEndsWithoutAStop(t *testing.T) {
	t.Parallel()
	s, _, _, st := stoppingStore(t)
	l, err := s.Acquire("dev", Request{Holder: "ci", TTL: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Release("dev", l.Token); err != nil {
		t.Fatal(err)
	}
	if got := st.list(); len(got) != 0 {
		t.Fatalf("a run lease's end stopped %v", got)
	}
}

// An ephemeral pool names its environments with its own prefix.
//
// Requirements: HMD_CLI_NEURONSPHERE_NERD043_SPEC001
func TestAPoolNamesWithItsPrefix(t *testing.T) {
	t.Parallel()
	p := &Pool{Prefix: "eph-", Size: 2}
	if got := p.Candidates(); len(got) != 2 || got[0] != "eph-1" || got[1] != "eph-2" {
		t.Fatalf("Candidates() = %v", got)
	}
	if got := (&Pool{Members: []string{"local"}, Size: 2}).Candidates(); got[1] != "cc-1" {
		t.Fatalf("default prefix: %v", got)
	}
}

// An environment an ephemeral lease holds counts as running against the cap,
// whatever its containers say, and the cap counts environments outside the
// pool: a person's own. At the cap the next ephemeral start waits; nothing is
// evicted.
//
// Requirements: HMD_CLI_NEURONSPHERE_NERD043_SPEC003
func TestTheHostCapCountsEveryEnvironmentAndHoldsBackEphemeralStarts(t *testing.T) {
	t.Parallel()
	s, _, _ := testStore(t)
	registered := []string{"local"}
	p := &Pool{
		Prefix: "eph-", Size: 3, MaxRunning: 2,
		Registered: func() ([]string, error) { return registered, nil },
		Create: func(name string) error {
			registered = append(registered, name)
			return nil
		},
		// local is a person's environment, running outside any lease.
		Running: func() map[string]bool { return map[string]bool{"local": true} },
		Counted: []string{"local"},
	}
	first, err := s.AcquireFromPool(context.Background(), p, ephemeralReq("g1", 0), false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if first.Env != "eph-1" || !first.Created {
		t.Fatalf("first = %+v", first)
	}
	_, err = s.AcquireFromPool(context.Background(), p, ephemeralReq("g2", 0), false, nil)
	var busy *PoolBusyError
	if !errors.As(err, &busy) || busy.MaxRunning != 2 {
		t.Fatalf("second = %v, want the cap", err)
	}
	if len(busy.Running) != 2 {
		t.Errorf("refusal names %v, want local and eph-1", busy.Running)
	}
}
