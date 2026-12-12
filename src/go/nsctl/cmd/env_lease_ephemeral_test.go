package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neuronsphere/hmd-cli-neuronsphere/internal/lease"
	"github.com/neuronsphere/hmd-cli-neuronsphere/internal/nserr"
	"github.com/neuronsphere/hmd-cli-neuronsphere/internal/registry"
)

// NERD043: an ephemeral lease is answered with an environment nsctl
// provisions, starts within the host cap, and stops warm when it ends.

type startRecorder struct {
	mu   sync.Mutex
	envs []string
	err  error
}

func (r *startRecorder) got() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.envs...)
}

func recordStarts(t *testing.T) *startRecorder {
	t.Helper()
	r := &startRecorder{}
	stubStart(t, func(_ context.Context, _ *Options, _, slug string, _ startOptions) error {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.envs = append(r.envs, slug)
		return r.err
	})
	return r
}

func ephemeralAcquire(t *testing.T, home string, extra ...string) (lease.Lease, string, error) {
	t.Helper()
	args := append([]string{"env", "lease", "acquire", "--ephemeral", "--holder", "goblin", "--pid", "0", "--json"}, extra...)
	out, stderr, err := run(t, fakeEnv(map[string]string{"HMD_HOME": home}), args...)
	if err != nil {
		return lease.Lease{}, stderr, err
	}
	return decodeLease(t, out), stderr, nil
}

// An ephemeral acquire registers eph-1, starts it, and hands it over running,
// scoped ephemeral; never a person's environment.
//
// Requirements: HMD_CLI_NEURONSPHERE_NERD043_SPEC001, HMD_CLI_NEURONSPHERE_NERD043_SPEC002
func TestEphemeralAcquireProvisionsAndStarts(t *testing.T) {
	starts := recordStarts(t)
	stubStop(t)
	home := registryHome(t, twoEnvRegistry)

	l, stderr, err := ephemeralAcquire(t, home)
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	if l.Env != "eph-1" || l.Scope != lease.ScopeEphemeral || !l.Started {
		t.Fatalf("lease = %+v", l)
	}
	if got := starts.got(); len(got) != 1 || got[0] != "eph-1" {
		t.Fatalf("started %v, want [eph-1]", got)
	}
	reg, err := registry.Load(home, fakeEnv(map[string]string{"HMD_HOME": home}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reg.Environment("eph-1", nil); err != nil {
		t.Errorf("eph-1 not registered: %v", err)
	}

	second, _, err := ephemeralAcquire(t, home)
	if err != nil {
		t.Fatal(err)
	}
	if second.Env != "eph-2" {
		t.Fatalf("second = %s, want eph-2", second.Env)
	}
	// [ephemeral] size defaults to two; a third waits or, without --wait,
	// is busy -- never answered with local or dev.
	_, _, err = ephemeralAcquire(t, home)
	if nserr.CodeOf(err) != nserr.InUse {
		t.Fatalf("third = %v, want InUse", err)
	}
}

// Releasing an ephemeral lease by its token stops the environment, keeping it
// registered for the next.
//
// Requirements: HMD_CLI_NEURONSPHERE_NERD043_SPEC004
func TestReleasingAnEphemeralLeaseStopsItWarm(t *testing.T) {
	recordStarts(t)
	stops := stubStop(t)
	home := registryHome(t, twoEnvRegistry)
	l, _, err := ephemeralAcquire(t, home)
	if err != nil {
		t.Fatal(err)
	}
	_, stderr, err := run(t, fakeEnv(map[string]string{"HMD_HOME": home}),
		"env", "lease", "release", l.Env, "--token", l.Token)
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	if got := stops.got(); len(got) != 1 || got[0] != "eph-1" {
		t.Fatalf("stopped %v, want [eph-1]", got)
	}
	again, _, err := ephemeralAcquire(t, home)
	if err != nil || again.Env != "eph-1" {
		t.Fatalf("reacquire = %+v %v, want the warm eph-1 back", again, err)
	}
}

// The host cap counts every running environment and holds back an ephemeral
// start, naming the cap; nothing is stopped to make room.
//
// Requirements: HMD_CLI_NEURONSPHERE_NERD043_SPEC003
func TestTheHostCapHoldsBackAnEphemeralStart(t *testing.T) {
	recordStarts(t)
	stops := stubStop(t)
	home := registryHome(t, twoEnvRegistry)
	writePool(t, home, "[host]\nmax_running = 1\n")

	if _, _, err := ephemeralAcquire(t, home); err != nil {
		t.Fatal(err)
	}
	_, _, err := ephemeralAcquire(t, home)
	if nserr.CodeOf(err) != nserr.InUse || !strings.Contains(err.Error(), "max_running") {
		t.Fatalf("got %v, want InUse naming the cap", err)
	}
	if got := stops.got(); len(got) != 0 {
		t.Errorf("stopped %v to make room", got)
	}
}

// An environment that will not start is not handed over: the lease is given
// back and the acquire fails.
//
// Requirements: HMD_CLI_NEURONSPHERE_NERD043_SPEC002
func TestAnEphemeralEnvironmentThatWillNotStartIsReleased(t *testing.T) {
	starts := recordStarts(t)
	starts.err = errors.New("k3s did not come up")
	stubStop(t)
	home := registryHome(t, twoEnvRegistry)

	_, _, err := ephemeralAcquire(t, home)
	if err == nil || !strings.Contains(err.Error(), "k3s did not come up") {
		t.Fatalf("got %v", err)
	}
	out, _, err := run(t, fakeEnv(map[string]string{"HMD_HOME": home}), "env", "lease", "list", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var listed struct {
		Leases []lease.Lease `json:"leases"`
	}
	if err := json.Unmarshal([]byte(out), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Leases) != 0 {
		t.Errorf("leases after a failed start: %+v", listed.Leases)
	}
}

// --ephemeral names no environment and is not a pool, session or steal.
//
// Requirements: HMD_CLI_NEURONSPHERE_NERD043_SPEC002
func TestEphemeralFlagConflicts(t *testing.T) {
	home := registryHome(t, twoEnvRegistry)
	env := fakeEnv(map[string]string{"HMD_HOME": home})
	for _, extra := range [][]string{{"dev"}, {"--pool"}, {"--session"}, {"--steal"}} {
		args := append([]string{"env", "lease", "acquire", "--ephemeral", "--pid", "0"}, extra...)
		if _, _, err := run(t, env, args...); nserr.CodeOf(err) != nserr.Usage {
			t.Errorf("%v: got %v, want Usage", extra, err)
		}
	}
}

// A person cannot add an environment wearing the ephemeral prefix: its name
// would say a class it is not.
//
// Requirements: HMD_CLI_NEURONSPHERE_NERD043_SPEC001
func TestEnvAddRefusesTheEphemeralPrefix(t *testing.T) {
	home := registryHome(t, twoEnvRegistry)
	_, _, err := run(t, fakeEnv(map[string]string{"HMD_HOME": home}), "env", "add", "eph-7")
	if nserr.CodeOf(err) != nserr.Usage || !strings.Contains(err.Error(), "ephemeral") {
		t.Fatalf("got %v", err)
	}
}

// A person's own start is never refused by the cap; it warns when it takes
// the host over it.
//
// Requirements: HMD_CLI_NEURONSPHERE_NERD043_SPEC003
func TestALongRunningStartIsWarnedNotRefused(t *testing.T) {
	starts := recordStarts(t)
	stubStop(t)
	home := registryHome(t, twoEnvRegistry)
	writePool(t, home, "[host]\nmax_running = 1\n")
	if _, _, err := ephemeralAcquire(t, home); err != nil {
		t.Fatal(err)
	}
	_, stderr, err := run(t, fakeEnv(map[string]string{"HMD_HOME": home}), "env", "start", "dev")
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	if got := starts.got(); len(got) != 2 || got[1] != "dev" {
		t.Fatalf("started %v, want dev started", got)
	}
	if !strings.Contains(stderr, "max_running") || !strings.Contains(stderr, "eph-1") {
		t.Errorf("no warning naming the cap and what runs:\n%s", stderr)
	}
}

// env list says each environment's class.
//
// Requirements: HMD_CLI_NEURONSPHERE_NERD043_SPEC001
func TestEnvListShowsTheClass(t *testing.T) {
	recordStarts(t)
	stubStop(t)
	home := registryHome(t, twoEnvRegistry)
	if _, _, err := ephemeralAcquire(t, home); err != nil {
		t.Fatal(err)
	}
	out, _, err := run(t, fakeEnv(map[string]string{"HMD_HOME": home}), "env", "list", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var items []struct {
		Name  string `json:"name"`
		Class string `json:"class"`
	}
	if err := json.Unmarshal([]byte(out), &items); err != nil {
		t.Fatalf("%q: %v", out, err)
	}
	want := map[string]string{"local": "long-running", "dev": "long-running", "eph-1": "ephemeral"}
	for _, it := range items {
		if want[it.Name] != it.Class {
			t.Errorf("%s: class %q, want %q", it.Name, it.Class, want[it.Name])
		}
	}
	table, _, err := run(t, fakeEnv(map[string]string{"HMD_HOME": home}), "env", "list")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(table, "CLASS") || !strings.Contains(table, "ephemeral") {
		t.Errorf("table lacks the class:\n%s", table)
	}
}

// A stopped ephemeral environment is a purge candidate; nothing purges it
// unless a person runs env purge.
//
// Requirements: HMD_CLI_NEURONSPHERE_NERD043_SPEC004
func TestPurgeOffersStoppedEphemeralEnvironments(t *testing.T) {
	recordStarts(t)
	stubStop(t)
	home := registryHome(t, twoEnvRegistry)
	l, _, err := ephemeralAcquire(t, home)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := run(t, fakeEnv(map[string]string{"HMD_HOME": home}),
		"env", "lease", "release", l.Env, "--token", l.Token); err != nil {
		t.Fatal(err)
	}
	markReleased(t, home, "eph-1", time.Now().Add(-3*time.Hour))
	out, stderr, err := run(t, purgeEnv(home), "env", "purge", "--idle", "2h", "--dry-run")
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	if !strings.Contains(out, "eph-1") {
		t.Errorf("dry run does not offer eph-1:\n%s", out)
	}
}

// A listing and whoami name an ephemeral lease as such, and its end is not
// reported as a session's (found in the end-to-end run).
//
// Requirements: HMD_CLI_NEURONSPHERE_NERD043_SPEC004
func TestAnEphemeralLeaseIsNamedAsOne(t *testing.T) {
	recordStarts(t)
	home := registryHome(t, twoEnvRegistry)
	env := fakeEnv(map[string]string{"HMD_HOME": home})
	l, _, err := ephemeralAcquire(t, home)
	if err != nil {
		t.Fatal(err)
	}
	out, _, err := run(t, env, "env", "lease", "list")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "eph-1        ephemeral ") {
		t.Errorf("list does not name the scope:\n%s", out)
	}
	who, _, err := run(t, env, "env", "lease", "whoami", "--token", l.Token)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(who, "scope        ephemeral") {
		t.Errorf("whoami:\n%s", who)
	}
	_, stderr, err := run(t, env, "env", "lease", "release", l.Env, "--token", l.Token)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stderr, "An ephemeral lease on eph-1 ended; stopping it") {
		t.Errorf("release stderr: %q", stderr)
	}
}
