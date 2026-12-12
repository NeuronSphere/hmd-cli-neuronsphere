package environment

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/neuronsphere/hmd-cli-neuronsphere/internal/bom"
	"github.com/neuronsphere/hmd-cli-neuronsphere/internal/reconcile"
	"github.com/neuronsphere/hmd-cli-neuronsphere/internal/registry"
)

func noContainers(t *testing.T) {
	t.Helper()
	prev := containerNames
	containerNames = func(context.Context) map[string]bool { return map[string]bool{} }
	t.Cleanup(func() { containerNames = prev })
}

// What env vars prints for an environment is what every deploy into it runs
// with, from the same configuration, plus the names a client reads: the
// environment, its account and its network.
//
// Requirements: HMD_CLI_NEURONSPHERE_NERD042_SPEC001
func TestClientVarsAreTheDeployConfigs(t *testing.T) {
	noContainers(t)
	home := registryHome(t)
	opts := testOptions(home, map[string]string{"AWS_REGION": "eu-west-1"})

	cv, err := EnvClientVars(context.Background(), opts, "local")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := registry.Load(home, opts.Lookup)
	if err != nil {
		t.Fatal(err)
	}
	env, _ := reg.Environment("local", opts.Lookup)
	cfg, err := deployConfigFor(context.Background(), opts, reg, env)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range cfg.EnvironmentVars() {
		if cv.Vars[k] != v {
			t.Errorf("%s: env vars %q, deploy %q", k, cv.Vars[k], v)
		}
	}
	for k, want := range map[string]string{
		"HMD_LOCAL_ENV":            "local",
		"HMD_ACCOUNT":              "000000000001",
		"HMD_LOCAL_DOCKER_NETWORK": "net",
		"HMD_DID":                  "local",
		"AWS_ACCESS_KEY_ID":        "000000000001",
		"AWS_DEFAULT_REGION":       "eu-west-1",
	} {
		if cv.Vars[k] != want {
			t.Errorf("%s = %q, want %q", k, cv.Vars[k], want)
		}
	}
	if cv.Environment != "local" {
		t.Errorf("environment %q", cv.Environment)
	}
	for k, v := range cv.Vars {
		if v == "" {
			t.Errorf("%s is printed empty", k)
		}
	}
}

// An environment that is not registered is refused, with its name.
//
// Requirements: HMD_CLI_NEURONSPHERE_NERD042_SPEC001
func TestClientVarsRefuseAnUnknownEnvironment(t *testing.T) {
	noContainers(t)
	opts := testOptions(registryHome(t), nil)
	_, err := EnvClientVars(context.Background(), opts, "nope")
	if err == nil || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("got %v", err)
	}
}

// The BOM digest names what was last applied: it is empty before anything is,
// changes when an entry or a working tree changes, and does not depend on the
// order entries were recorded in.
//
// Requirements: HMD_CLI_NEURONSPHERE_NERD042_SPEC002
func TestBOMDigest(t *testing.T) {
	noContainers(t)
	home := registryHome(t)
	opts := testOptions(home, nil)
	state := filepath.Join(home, "env")
	if err := os.MkdirAll(state, 0o755); err != nil {
		t.Fatal(err)
	}
	digest := func() string {
		t.Helper()
		cv, err := EnvClientVars(context.Background(), opts, "local")
		if err != nil {
			t.Fatal(err)
		}
		return cv.BOMDigest
	}
	if d := digest(); d != "" {
		t.Fatalf("nothing applied, digest %q", d)
	}

	a := bom.Entry{RepoInstanceName: "a", RepoClassName: "hmd-ms-a", RepoClassVersion: "1.0"}
	b := bom.Entry{RepoInstanceName: "b", RepoClassName: "hmd-ms-b", RepoClassVersion: "2.0"}
	write := func(entries []bom.Entry, trees map[string]string) string {
		t.Helper()
		if err := reconcile.WriteSnapshot(state, entries, nil, trees); err != nil {
			t.Fatal(err)
		}
		return digest()
	}
	d1 := write([]bom.Entry{a, b}, nil)
	if !strings.HasPrefix(d1, "sha256:") {
		t.Fatalf("digest %q", d1)
	}
	if d := write([]bom.Entry{b, a}, nil); d != d1 {
		t.Errorf("order changed the digest: %s vs %s", d, d1)
	}
	b.RepoClassVersion = "2.1"
	if d := write([]bom.Entry{a, b}, nil); d == d1 {
		t.Error("a new version did not change the digest")
	}
	b.RepoClassVersion = "2.0"
	if d := write([]bom.Entry{a, b}, map[string]string{"a": "tree-1"}); d == d1 {
		t.Error("a working tree's digest did not change the digest")
	}
}
