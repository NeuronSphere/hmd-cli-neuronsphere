package runner

import (
	"strings"
	"testing"

	"github.com/neuronsphere/hmd-cli-neuronsphere/internal/msdeploy"
)

func envConfig() Config {
	return Config{
		Network:              "neuronsphere_default-abc",
		FlociEndpoint:        "http://neuronsphere:4566",
		AccountID:            "000000000002",
		DeploymentServiceURL: "http://hmd_proxy/hmd_ms_deployment",
		LocalProxy:           "http://hmd_proxy/cc-1",
		K3sCluster:           "k3s-abc",
		K3sContainer:         "k3s-abc-server",
		Environment:          "cc-1",
		DeploymentID:         "d0c",
		Region:               "reg2",
		CustomerCode:         "acme",
		Extra:                map[string]string{"AWS_REGION": "eu-west-1"},
	}
}

// The environment's variables are the environment's: its account, deployment
// id, services and cluster, and nothing that belongs to one node or to the
// deploy container.
//
// Requirements: HMD_CLI_NEURONSPHERE_NERD042_SPEC001
func TestEnvironmentVarsAreTheEnvironments(t *testing.T) {
	got := envConfig().EnvironmentVars()
	want := map[string]string{
		"AWS_ENDPOINT_URL":               "http://neuronsphere:4566",
		"AWS_ACCESS_KEY_ID":              "000000000002",
		"AWS_SECRET_ACCESS_KEY":          "dummykey",
		"AWS_DEFAULT_REGION":             "eu-west-1",
		"HMD_ENVIRONMENT":                "local",
		"HMD_DEPLOYMENT_SERVICE_URL":     "http://hmd_proxy/hmd_ms_deployment",
		"NS_LOCAL_PROXY":                 "http://hmd_proxy/cc-1",
		"HMD_LOCAL_K3S_CLUSTER_NAME":     "k3s-abc",
		"HMD_LOCAL_K3S_CONTAINER":        "k3s-abc-server",
		"HMD_ARTIFACT_LIBRARIAN_URL":     LocalArtifactLibrarianURL,
		"HMD_ARTIFACT_LIBRARIAN_API_KEY": LocalArtifactLibrarianAPIKey,
		"HMD_CUSTOMER_CODE":              "acme",
		"HMD_DID":                        "d0c",
		"HMD_REGION":                     "reg2",
		"HMD_HOSTNAME":                   "localhost",
	}
	if len(got) != len(want) {
		t.Fatalf("got %d variables, want %d:\n%v", len(got), len(want), got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
	for _, k := range []string{"HMD_HOME", "DOCKER_USERNAME", "HMD_INSTANCE_NAME", "HMD_INSTANCE_CONFIG"} {
		if _, ok := got[k]; ok {
			t.Errorf("%s belongs to one deploy, not to the environment", k)
		}
	}
}

// Every deploy into the environment is given exactly these values: what nsctl
// env vars prints and what a deploy runs with come from one function.
//
// Requirements: HMD_CLI_NEURONSPHERE_NERD042_SPEC001
func TestADeployCarriesTheEnvironmentVars(t *testing.T) {
	r := &Runner{Config: envConfig()}
	args := r.dockerArgs(msdeploy.DeploymentNode{InstanceName: "svc", RepoClassName: "hmd-ms-x", Version: "1.0"},
		"/ws", "/script.sh", false)
	set := map[string]string{}
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "-e" {
			k, v, _ := strings.Cut(args[i+1], "=")
			set[k] = v
		}
	}
	for k, v := range r.Config.EnvironmentVars() {
		if set[k] != v {
			t.Errorf("deploy has %s=%q, env vars says %q", k, set[k], v)
		}
	}
}
