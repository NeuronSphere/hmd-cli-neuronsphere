package cmd

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/neuronsphere/hmd-cli-neuronsphere/internal/nserr"
)

// env vars --json prints the environment, its variables and its BOM digest
// (none before anything is applied); env names the environment as every verb
// does.
//
// Requirements: HMD_CLI_NEURONSPHERE_NERD042_SPEC001, HMD_CLI_NEURONSPHERE_NERD042_SPEC002
func TestEnvVarsJSON(t *testing.T) {
	t.Parallel()
	home := registryHome(t, twoEnvRegistry)
	env := fakeEnv(map[string]string{"HMD_HOME": home})

	out, _, err := run(t, env, "env", "vars", "dev", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Environment string            `json:"environment"`
		Vars        map[string]string `json:"vars"`
		BOMDigest   *string           `json:"bom_digest"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%q: %v", out, err)
	}
	if got.Environment != "dev" || got.Vars["HMD_LOCAL_ENV"] != "dev" || got.Vars["HMD_DID"] == "" || got.Vars["HMD_ACCOUNT"] == "" {
		t.Fatalf("got %+v", got)
	}
	if got.BOMDigest != nil {
		t.Errorf("nothing applied, bom_digest %q", *got.BOMDigest)
	}

	// HMD_LOCAL_ENV picks the environment, as for every verb.
	out, _, err = run(t, fakeEnv(map[string]string{"HMD_HOME": home, "HMD_LOCAL_ENV": "dev"}), "env", "vars", "--json")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `"environment": "dev"`) {
		t.Errorf("HMD_LOCAL_ENV not honoured: %s", out)
	}
}

// --shell prints only quoted export lines, in name order, for eval.
//
// Requirements: HMD_CLI_NEURONSPHERE_NERD042_SPEC001
func TestEnvVarsShell(t *testing.T) {
	t.Parallel()
	home := registryHome(t, twoEnvRegistry)
	out, _, err := run(t, fakeEnv(map[string]string{"HMD_HOME": home}), "env", "vars", "dev", "--shell")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	prev := ""
	for _, l := range lines {
		if !strings.HasPrefix(l, "export ") || !strings.Contains(l, "='") || !strings.HasSuffix(l, "'") {
			t.Fatalf("not a quoted export line: %q", l)
		}
		if l < prev {
			t.Errorf("not in name order: %q after %q", l, prev)
		}
		prev = l
	}
	if !strings.Contains(out, "export HMD_LOCAL_ENV='dev'\n") {
		t.Errorf("no HMD_LOCAL_ENV in %s", out)
	}
}

// A value with a quote is quoted so eval reads it back unchanged.
//
// Requirements: HMD_CLI_NEURONSPHERE_NERD042_SPEC001
func TestShellQuote(t *testing.T) {
	if got := shellQuote("it's"); got != `'it'\''s'` {
		t.Errorf("got %s", got)
	}
}

// An unknown environment is refused as a usage error, by name; --shell and
// --json are not both taken.
//
// Requirements: HMD_CLI_NEURONSPHERE_NERD042_SPEC001
func TestEnvVarsRefusals(t *testing.T) {
	t.Parallel()
	home := registryHome(t, twoEnvRegistry)
	env := fakeEnv(map[string]string{"HMD_HOME": home})
	_, _, err := run(t, env, "env", "vars", "nope")
	if nserr.CodeOf(err) != nserr.Usage || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("got %v", err)
	}
	if _, _, err := run(t, env, "env", "vars", "dev", "--shell", "--json"); nserr.CodeOf(err) != nserr.Usage {
		t.Fatalf("got %v", err)
	}
}

// A lease's --shell exports are its token and the leased environment's
// variables, so eval points hmd bender at it.
//
// Requirements: HMD_CLI_NEURONSPHERE_NERD042_SPEC003
func TestLeaseShellExportsTheEnvironmentsVars(t *testing.T) {
	t.Parallel()
	home := registryHome(t, twoEnvRegistry)
	out, _, err := run(t, fakeEnv(map[string]string{"HMD_HOME": home}),
		"env", "lease", "acquire", "dev", "--holder", "a", "--pid", "0", "--shell")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"export NSCTL_LEASE_TOKEN=", "export HMD_LOCAL_ENV='dev'", "export HMD_DID=", "export HMD_ACCOUNT="} {
		if !strings.Contains(out, want) {
			t.Errorf("--shell output lacks %q:\n%s", want, out)
		}
	}
	if !strings.HasPrefix(out, "export NSCTL_LEASE_TOKEN=") {
		t.Errorf("the token comes first:\n%s", out)
	}
}
