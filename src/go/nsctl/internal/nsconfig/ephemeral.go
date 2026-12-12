package nsconfig

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// DefaultEphemeralPrefix names ephemeral environments: eph-1, eph-2, ...
const DefaultEphemeralPrefix = "eph-"

// DefaultEphemeralSize is how many ephemeral environments may be registered
// when the file does not say. Each is a full environment kept warm on disk.
const DefaultEphemeralSize = 2

// poolPrefix is the pool's own created-environment prefix (lease.CreatedPrefix;
// this package does not import that one).
const poolPrefix = "cc-"

var prefixRe = regexp.MustCompile(`^[a-z][a-z0-9]*-$`)

// Ephemeral is the [ephemeral] table: the environments nsctl provisions for a
// lease that asks for one, and stops warm when it ends (NERD043 SPEC001).
type Ephemeral struct {
	// Prefix names them, followed by a number. A name of that shape is an
	// ephemeral environment's and no one else's.
	Prefix string `toml:"prefix,omitempty"`
	// Size caps how many may be registered, stopped or running.
	Size int `toml:"size,omitempty"`
}

// Host is the [host] table: limits on the whole HMD_HOME.
type Host struct {
	// MaxRunning caps how many environments of any class may run at once.
	// Only an ephemeral start is held back by it; 0 is no cap (NERD043
	// SPEC003).
	MaxRunning int `toml:"max_running,omitempty"`
}

// IsEphemeral reports whether name is one of these environments: the prefix
// followed by a positive number.
func (e Ephemeral) IsEphemeral(name string) bool {
	rest, ok := strings.CutPrefix(name, e.Prefix)
	if !ok || rest == "" {
		return false
	}
	n, err := strconv.Atoi(rest)
	return err == nil && n > 0 && strconv.Itoa(n) == rest
}

func (e *Ephemeral) validate() error {
	if e.Prefix != "" {
		if !prefixRe.MatchString(e.Prefix) {
			return fmt.Errorf("[ephemeral] prefix %q must be lowercase letters and digits ending in '-', such as \"eph-\"", e.Prefix)
		}
		if e.Prefix == poolPrefix {
			return fmt.Errorf("[ephemeral] prefix %q is the pool's; ephemeral environments need their own", e.Prefix)
		}
	}
	if e.Size < 0 {
		return fmt.Errorf("[ephemeral] size must be zero or more, not %d", e.Size)
	}
	return nil
}

func (h *Host) validate() error {
	if h.MaxRunning < 0 {
		return fmt.Errorf("[host] max_running must be zero or more, not %d", h.MaxRunning)
	}
	return nil
}

// EphemeralEnvs is the effective [ephemeral] table. A nil Config gets the
// defaults.
func (c *Config) EphemeralEnvs() Ephemeral {
	out := Ephemeral{Prefix: DefaultEphemeralPrefix, Size: DefaultEphemeralSize}
	if c == nil || c.Ephemeral == nil {
		return out
	}
	if c.Ephemeral.Prefix != "" {
		out.Prefix = c.Ephemeral.Prefix
	}
	if c.Ephemeral.Size > 0 {
		out.Size = c.Ephemeral.Size
	}
	return out
}

// HostLimits is the effective [host] table.
func (c *Config) HostLimits() Host {
	if c == nil || c.Host == nil {
		return Host{}
	}
	return *c.Host
}
