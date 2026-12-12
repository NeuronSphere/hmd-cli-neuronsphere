.. NERD042 Environment client variables: nsctl prints, for one environment, every variable a client needs to reach it

NERD042 Environment Client Variables
====================================

.. req:: nsctl shall print, for one named environment, every variable a client such as hmd bender needs to reach that environment, from the same code that sets them for a deploy
    :id: HMD_CLI_NEURONSPHERE_NERD042
    :status: draft
    :author: operator
    :links: HMD_CLI_NEURONSPHERE_NERD035, HMD_GOBLINS_NERD004_SPEC003

    ``nsctl env lease acquire --shell`` exports ``HMD_LOCAL_ENV`` and
    ``NSCTL_LEASE_TOKEN``, and its help says this points ``hmd deploy``
    and ``hmd bender`` at the leased environment. It does not:

    * neither reads ``HMD_LOCAL_ENV``;
    * ``hmd bender`` takes the environment from ``HMD_DID``,
      ``HMD_ACCOUNT``, ``HMD_ENVIRONMENT``, ``HMD_REGION`` and
      ``HMD_CUSTOMER_CODE``, and falls back to defaults that name the
      ``local`` environment;
    * a Robot suite run under a lease on ``cc-1`` therefore tests
      ``local``.

    nsctl's deploy runner already computes these values for each
    environment and hands them to every deploy it runs. nsctl shall print
    the same values for a client, from the same function, so a client
    that reads its usual variables reaches the environment named, and no
    client learns about leases.

    Out of scope:

    * changing ``hmd-cli-bender`` or ``hmd-cli-deploy`` to read
      ``HMD_LOCAL_ENV``. They keep reading their own variables;
    * per-node values (instance name, repository, resolved
      configuration), which belong to one deploy, not to an environment.

Created 2026-12-12, at the operator's request, for goblin teams that test
their changes on leased environments (``HMD_CLI_NSX_NERD029``). It is
what nsctl needs in order to be a goblins environment-lease provider:
the provider's ``Vars`` operation is ``nsctl env vars --json``
(``HMD_GOBLINS_NERD004_SPEC003``).

Acceptance
----------

* ``eval "$(nsctl env vars cc-1 --shell)"; hmd bender`` runs its suite
  against ``cc-1``: the suite's requests carry ``cc-1``'s account and
  deployment id, and nothing in ``local`` changes.
* ``eval "$(nsctl env lease acquire --pool --wait --shell)"`` exports
  the same variables for the environment it leased.
* A unit test shows that the runner's environment-level variables for a
  deploy and ``nsctl env vars`` for the same environment are equal.
* ``go test ./...`` passes.

.. spec:: The runner's environment-level variables come from one function, and nsctl env vars prints them
    :id: HMD_CLI_NEURONSPHERE_NERD042_SPEC001
    :status: draft
    :links: HMD_CLI_NEURONSPHERE_NERD042
    :author: operator

    The environment-level part of ``Runner.dockerArgs``'s variable map in
    ``internal/runner/runner.go`` moves into one exported function of
    ``runner.Config``: the Floci endpoint and account selector, region,
    ``HMD_ENVIRONMENT``, deployment service URL, local proxy, k3s cluster
    and container, Artifact Librarian, customer code, deployment id and
    region. The deploy runner adds its per-node values to that map, as it
    does today.

    ``nsctl env vars [<env>]`` prints that map for the environment named,
    then ``HMD_LOCAL_ENV``, then ``HMD_ACCOUNT`` (the account selector,
    under the name ``hmd bender`` reads). ``HMD_HOME`` is the caller's,
    not the runner's container path. The environment is resolved as every
    verb resolves it: name, then ``HMD_LOCAL_ENV``, then the default.

    ``--shell`` prints ``export`` lines with quoted values, and ``--json``
    prints an object. A value nsctl cannot derive, because the
    environment has not been started, is refused with the environment's
    name and the command that starts it. It is never printed empty.

.. spec:: nsctl env vars reports a digest of the environment's BOM
    :id: HMD_CLI_NEURONSPHERE_NERD042_SPEC002
    :status: draft
    :links: HMD_CLI_NEURONSPHERE_NERD042
    :author: operator

    ``--json`` includes ``bom_digest``, the SHA-256 of the environment's
    BOM in its canonical JSON form: instances sorted by name, each with
    its repository class, version and source (a working tree's digest
    where ``HMD_CLI_NEURONSPHERE_NERD034_SPEC002`` records one). The same
    BOM gives the same digest on any host. A test result that records it
    says what it ran against.

.. spec:: A lease's shell exports include the leased environment's variables
    :id: HMD_CLI_NEURONSPHERE_NERD042_SPEC003
    :status: draft
    :links: HMD_CLI_NEURONSPHERE_NERD042, HMD_CLI_NEURONSPHERE_NERD035
    :author: operator

    ``nsctl env lease acquire --shell`` prints ``NSCTL_LEASE_TOKEN``
    followed by what ``nsctl env vars <leased env> --shell`` prints.
    The help no longer claims anything the exports do not do.
