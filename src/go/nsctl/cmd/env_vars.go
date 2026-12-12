package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/neuronsphere/hmd-cli-neuronsphere/internal/environment"
	"github.com/neuronsphere/hmd-cli-neuronsphere/internal/nserr"
	"github.com/spf13/cobra"
)

func newEnvVarsCommand(opts *Options) *cobra.Command {
	var shell, asJSON bool
	cmd := &cobra.Command{
		Use:   "vars [name]",
		Short: "Print the variables a client needs to reach an environment",
		Long: `Prints, for the named environment (default: the one HMD_LOCAL_ENV or the
registry names), the variables every deploy into it is given -- its account,
deployment id, region, customer code, and its services and cluster as seen
from its Docker network -- plus HMD_LOCAL_ENV, HMD_ACCOUNT and
HMD_LOCAL_DOCKER_NETWORK (NERD042).

They come from the same code that sets them for a deploy, so a client that
reads its usual variables, such as hmd bender, reaches this environment and
no other. Every value comes from the registry, so a stopped environment
answers too.

--json adds bom_digest, a digest of what was last applied there, which a test
result can record as what it ran against. --shell prints quoted export lines
for eval.`,
		Example: `  eval "$(nsctl env vars cc-1 --shell)"; hmd bender
  nsctl env vars --json`,
		Args:          cobra.MaximumNArgs(1),
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if shell && asJSON {
				return nserr.New(nserr.Usage, "--shell and --json are two output formats; pass one")
			}
			home, err := opts.RequireHome()
			if err != nil {
				return err
			}
			var name string
			if len(args) == 1 {
				name = args[0]
			}
			cv, err := clientVars(cmd, opts, home, name)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			switch {
			case asJSON:
				enc := json.NewEncoder(out)
				enc.SetIndent("", "  ")
				return enc.Encode(cv)
			case shell:
				return printExports(out, cv.Vars)
			}
			for _, k := range sortedVarNames(cv.Vars) {
				fmt.Fprintf(out, "%s=%s\n", k, cv.Vars[k])
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&shell, "shell", false, "print export lines, for eval")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the environment, its variables and its bom_digest as JSON")
	return cmd
}

func clientVars(cmd *cobra.Command, opts *Options, home, name string) (*environment.ClientVars, error) {
	return environment.EnvClientVars(cmd.Context(), &environment.Options{
		Home: home, Lookup: opts.Lookup, Out: cmd.ErrOrStderr(), Err: cmd.ErrOrStderr(),
	}, name)
}

func sortedVarNames(vars map[string]string) []string {
	names := make([]string, 0, len(vars))
	for k := range vars {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}

// printExports writes one quoted export line per variable, in name order.
func printExports(out io.Writer, vars map[string]string) error {
	for _, k := range sortedVarNames(vars) {
		if _, err := fmt.Fprintf(out, "export %s=%s\n", k, shellQuote(vars[k])); err != nil {
			return err
		}
	}
	return nil
}

// shellQuote quotes s for a POSIX shell: single quotes, with each single quote
// closed, escaped and reopened.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
