package environment

import (
	"context"

	"github.com/neuronsphere/hmd-cli-neuronsphere/internal/container"
	"github.com/neuronsphere/hmd-cli-neuronsphere/internal/floci"
	"github.com/neuronsphere/hmd-cli-neuronsphere/internal/manifest"
	"github.com/neuronsphere/hmd-cli-neuronsphere/internal/nserr"
	"github.com/neuronsphere/hmd-cli-neuronsphere/internal/reconcile"
	"github.com/neuronsphere/hmd-cli-neuronsphere/internal/registry"
	"github.com/neuronsphere/hmd-cli-neuronsphere/internal/runner"
)

// containerNames lists the engine's containers, replaceable in tests.
var containerNames = func(ctx context.Context) map[string]bool { return container.New().ContainerNames(ctx) }

// deployConfigFor is the runner configuration every deploy into env runs
// with, apart from what one apply adds (the image, the kubeconfig mount, the
// trees to deploy from). Apply and EnvClientVars both start from it, so what
// a client is told about an environment is what its deploys were given
// (HMD_CLI_NEURONSPHERE_NERD042_SPEC001).
func deployConfigFor(ctx context.Context, opts *Options, reg *registry.Registry, env *registry.Environment) (runner.Config, error) {
	declared, err := manifest.Load(opts.Home, env.Slug, opts.Lookup)
	if err != nil {
		return runner.Config{}, nserr.Wrap(nserr.Usage, err)
	}
	mode := declared.SubstrateMode()
	if env.LegacyLayout {
		mode = manifest.SubstrateFull
	}
	steps := planFor(mode)
	names := floci.NamesFrom(opts.Lookup, env.DeploymentID, env.Slug)
	return runner.Config{
		Network:              reg.ControlPlane.Network,
		FlociEndpoint:        floci.InternalEndpoint,
		AccountID:            env.AccountID,
		DeploymentServiceURL: "http://hmd_proxy/hmd_ms_deployment",
		LocalProxy:           "http://hmd_proxy/" + env.Slug,
		K3sCluster:           clusterFor(steps, env.K3sCluster),
		K3sContainer:         clusterFor(steps, floci.K3sContainerName(env.K3sCluster, env.AccountID, containerNames(ctx))),
		Environment:          env.Slug,
		RepoHome:             opts.lookup("HMD_REPO_HOME"),
		Home:                 opts.Home,
		Lookup:               opts.Lookup,
		DeploymentID:         env.DeploymentID,
		Region:               names.Region,
		CustomerCode:         names.CustomerCode,
		Extra: map[string]string{
			"AWS_REGION": opts.lookup("AWS_REGION"),
		},
	}, nil
}

// ClientVars is what a client needs to reach one environment.
type ClientVars struct {
	Environment string            `json:"environment"`
	Vars        map[string]string `json:"vars"`
	BOMDigest   string            `json:"bom_digest,omitempty"`
}

// EnvClientVars returns, for the environment name (or HMD_LOCAL_ENV, or the
// default), the variables every deploy into it is given, plus HMD_LOCAL_ENV,
// HMD_ACCOUNT -- the account selector under the name hmd bender reads -- and
// HMD_LOCAL_DOCKER_NETWORK, the network its services are reached on
// (HMD_CLI_NEURONSPHERE_NERD042_SPEC001). Service addresses are as seen from
// that network, which is where a client such as bender runs its container.
// Every value comes from the registry, so a stopped environment answers too;
// a value with nothing to say, such as a cluster under a substrate without
// one, is left out rather than printed empty.
func EnvClientVars(ctx context.Context, opts *Options, name string) (*ClientVars, error) {
	reg, err := registry.Load(opts.Home, opts.Lookup)
	if err != nil {
		return nil, nserr.Wrap(nserr.Fail, err)
	}
	env, err := reg.Environment(name, opts.Lookup)
	if err != nil {
		return nil, nserr.Wrap(nserr.Usage, err)
	}
	cfg, err := deployConfigFor(ctx, opts, reg, env)
	if err != nil {
		return nil, err
	}
	vars := map[string]string{}
	for k, v := range cfg.EnvironmentVars() {
		if v != "" {
			vars[k] = v
		}
	}
	vars["HMD_LOCAL_ENV"] = env.Slug
	if env.AccountID != "" {
		vars["HMD_ACCOUNT"] = env.AccountID
	}
	if cfg.Network != "" {
		vars["HMD_LOCAL_DOCKER_NETWORK"] = cfg.Network
	}
	return &ClientVars{Environment: env.Slug, Vars: vars, BOMDigest: reconcile.BOMDigest(env.StatePath())}, nil
}
