package nsconfig

import (
	"strings"
	"testing"
)

// With no file, ephemeral environments are eph-1, eph-2, up to two, and the
// host has no running cap.
//
// Requirements: HMD_CLI_NEURONSPHERE_NERD043_SPEC001, HMD_CLI_NEURONSPHERE_NERD043_SPEC003
func TestEphemeralAndHostDefaults(t *testing.T) {
	t.Parallel()
	var cfg *Config
	if e := cfg.EphemeralEnvs(); e.Prefix != DefaultEphemeralPrefix || e.Size != DefaultEphemeralSize {
		t.Errorf("EphemeralEnvs() = %+v", e)
	}
	if h := cfg.HostLimits(); h.MaxRunning != 0 {
		t.Errorf("HostLimits() = %+v, want no cap", h)
	}
}

// Both tables are read from the file.
//
// Requirements: HMD_CLI_NEURONSPHERE_NERD043_SPEC001, HMD_CLI_NEURONSPHERE_NERD043_SPEC003
func TestEphemeralAndHostAreRead(t *testing.T) {
	t.Parallel()
	home := write(t, "[ephemeral]\nprefix = \"goblin-\"\nsize = 4\n\n[host]\nmax_running = 3\n")
	cfg, err := Load(home, noEnv)
	if err != nil {
		t.Fatal(err)
	}
	if e := cfg.EphemeralEnvs(); e.Prefix != "goblin-" || e.Size != 4 {
		t.Errorf("EphemeralEnvs() = %+v", e)
	}
	if h := cfg.HostLimits(); h.MaxRunning != 3 {
		t.Errorf("HostLimits() = %+v", h)
	}
}

// An ephemeral environment's name says its class, so the prefix may not be
// the pool's, a pool member may not wear it, and the limits are not negative.
//
// Requirements: HMD_CLI_NEURONSPHERE_NERD043_SPEC001, HMD_CLI_NEURONSPHERE_NERD043_SPEC003
func TestEphemeralRefusals(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]string{
		"[ephemeral]\nprefix = \"cc-\"\n":                      "prefix",
		"[ephemeral]\nprefix = \"Eph\"\n":                      "prefix",
		"[ephemeral]\nsize = -1\n":                             "size",
		"[host]\nmax_running = -2\n":                           "max_running",
		"[pool]\nmembers = [\"local\", \"eph-1\"]\nsize = 3\n": "eph-1",
	} {
		_, err := Load(write(t, body), noEnv)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want an error naming %s", body, err, want)
		}
	}
}

// IsEphemeral says whether a name is one ephemeral leasing creates: the
// prefix followed by a number.
//
// Requirements: HMD_CLI_NEURONSPHERE_NERD043_SPEC001
func TestIsEphemeral(t *testing.T) {
	t.Parallel()
	e := Ephemeral{Prefix: "eph-", Size: 2}
	for name, want := range map[string]bool{"eph-1": true, "eph-12": true, "eph-": false, "eph-a": false, "local": false, "cc-1": false, "xeph-1": false} {
		if got := e.IsEphemeral(name); got != want {
			t.Errorf("IsEphemeral(%q) = %v", name, got)
		}
	}
}
