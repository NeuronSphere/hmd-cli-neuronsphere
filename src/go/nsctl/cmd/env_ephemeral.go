package cmd

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/neuronsphere/hmd-cli-neuronsphere/internal/lease"
	"github.com/neuronsphere/hmd-cli-neuronsphere/internal/nsconfig"
	"github.com/neuronsphere/hmd-cli-neuronsphere/internal/nserr"
	"github.com/neuronsphere/hmd-cli-neuronsphere/internal/registry"
	"github.com/spf13/cobra"
)

// NERD043: ephemeral environments. nsctl provisions one for a lease that asks
// for it, starts it within the host's running cap, and stops it warm when the
// lease ends. A person's environments -- local, named, session -- are never
// handed out, and the cap never refuses or stops them.

// nsctlConfig is nsctl.toml, or nil -- every default -- when there is none.
func nsctlConfig(home string, opts *Options) (*nsconfig.Config, error) {
	cfg, err := nsconfig.Load(home, opts.Lookup)
	if errors.Is(err, nsconfig.ErrNoConfig) {
		return nil, nil
	}
	if err != nil {
		return nil, nserr.Wrap(nserr.Fail, err)
	}
	return cfg, nil
}

// registerEnvironment is how a pool registers an environment it creates.
func registerEnvironment(home string, opts *Options) func(string) error {
	return func(name string) error {
		_, err := registry.Update(home, opts.Lookup, "env lease: add "+name, func(r *registry.Registry) error {
			_, err := r.NewEnvironment(home, name, opts.Lookup)
			return err
		})
		return err
	}
}

// refuseEphemeralName refuses a person's environment named like an ephemeral
// one: its name would say a class it is not (NERD043 SPEC001).
func refuseEphemeralName(opts *Options, name string) error {
	home, err := opts.RequireHome()
	if err != nil {
		return err
	}
	cfg, err := nsctlConfig(home, opts)
	if err != nil {
		return err
	}
	if e := cfg.EphemeralEnvs(); e.IsEphemeral(name) {
		return nserr.New(nserr.Usage,
			"%q is named like an ephemeral environment ([ephemeral] prefix %q), which nsctl provisions for leases; name yours otherwise",
			name, e.Prefix)
	}
	return nil
}

// ephemeralPool is where an ephemeral acquire is placed: the [ephemeral]
// environments, under [host] max_running counted over every registered
// environment (NERD043 SPEC002, SPEC003).
func ephemeralPool(cmd *cobra.Command, opts *Options, home string, c *composition) (*lease.Pool, error) {
	cfg, err := nsctlConfig(home, opts)
	if err != nil {
		return nil, err
	}
	e, h := cfg.EphemeralEnvs(), cfg.HostLimits()
	all, err := registeredNames(home, opts)()
	if err != nil {
		return nil, nserr.Wrap(nserr.Fail, err)
	}
	p := &lease.Pool{
		Prefix:     e.Prefix,
		Size:       e.Size,
		Registered: registeredNames(home, opts),
		Create:     registerEnvironment(home, opts),
		MaxRunning: h.MaxRunning,
		Running:    poolRunning(cmd, opts, home),
		Counted:    all,
	}
	if c != nil {
		p.Score = sessionScore(home, opts, c.Manifest)
	}
	return p, nil
}

// acquireEphemeral places an ephemeral lease, starts its environment, and only
// then prints it: the caller is handed a running environment or nothing. An
// environment that will not start is given back, which stops it.
func acquireEphemeral(cmd *cobra.Command, opts *Options, home string, store *lease.Store, r lease.Request,
	c *composition, wait, noPull, asJSON, shell bool) error {
	p, err := ephemeralPool(cmd, opts, home, c)
	if err != nil {
		return err
	}
	lastAhead := -1
	l, err := store.AcquireFromPool(cmd.Context(), p, r, wait, func(ahead int) {
		if ahead != lastAhead {
			fmt.Fprintf(cmd.ErrOrStderr(), "Waiting for an ephemeral environment: %d lease(s) ahead\n", ahead)
			lastAhead = ahead
		}
	})
	if err != nil {
		return leaseError(err)
	}

	var startErr error
	if c != nil {
		startErr = bringUp(cmd, opts, home, l.Env, c, noPull, false)
	} else {
		out := cmd.ErrOrStderr()
		startErr = startEnvironment(cmd.Context(), opts, home, l.Env, startOptions{Out: out, Err: out})
	}
	if startErr != nil {
		code := nserr.CodeOf(startErr)
		if code == nserr.OK {
			code = nserr.Fail
		}
		relErr := store.Release(l.Env, l.Token)
		if relErr != nil {
			return nserr.New(code, "starting ephemeral environment %s: %v\nGiving its lease back also failed: %v", l.Env, startErr, relErr)
		}
		return nserr.New(code, "starting ephemeral environment %s: %v\nIts lease was given back.", l.Env, startErr)
	}
	l.Started = true
	return renderLease(cmd.OutOrStdout(), l, asJSON, shell, false, leasedVars(cmd, opts, home))
}

// warnOverHostCap tells a person whose start takes the host to or past [host]
// max_running which environments are running. It never refuses (NERD043
// SPEC003): only an ephemeral start is held back by the cap.
func warnOverHostCap(cmd *cobra.Command, opts *Options, home, slug string) {
	cfg, err := nsctlConfig(home, opts)
	if err != nil {
		return
	}
	limit := cfg.HostLimits().MaxRunning
	if limit <= 0 {
		return
	}
	running := map[string]bool{}
	for env := range poolRunning(cmd, opts, home)() {
		running[env] = true
	}
	if leases, _, err := leaseStore(cmd, opts, home).List(); err == nil {
		for _, l := range leases {
			if l.IsSession() || l.IsEphemeral() {
				running[l.Env] = true
			}
		}
	}
	if running[slug] {
		return
	}
	if len(running)+1 <= limit {
		return
	}
	names := make([]string, 0, len(running))
	for env := range running {
		names = append(names, env)
	}
	sort.Strings(names)
	fmt.Fprintf(cmd.ErrOrStderr(),
		"warning: starting %s takes this host to %d running environments, over [host] max_running = %d (running: %s). "+
			"Nothing is stopped; ephemeral leases will wait until the host is under the cap.\n",
		slug, len(running)+1, limit, strings.Join(names, ", "))
}

// classOf says each environment's class for env list: "ephemeral" for one
// named with the [ephemeral] prefix, "long-running" for every other.
func classOf(opts *Options) func(string) string {
	var e nsconfig.Ephemeral
	if home, err := opts.RequireHome(); err == nil {
		if cfg, err := nsctlConfig(home, opts); err == nil {
			e = cfg.EphemeralEnvs()
		}
	}
	if e.Prefix == "" {
		e = (*nsconfig.Config)(nil).EphemeralEnvs()
	}
	return func(name string) string {
		if e.IsEphemeral(name) {
			return "ephemeral"
		}
		return "long-running"
	}
}
