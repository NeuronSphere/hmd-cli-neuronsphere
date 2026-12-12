.. NERD043 Ephemeral environments: nsctl provisions an environment for a lease, within a host-wide running cap, and stops it warm on release, without touching the environments people keep

NERD043 Ephemeral Environments
==============================

.. req:: nsctl shall provision an ephemeral environment for a lease that asks for one, start it only within a host-wide running cap that never refuses or stops a person's own environments, and stop it warm when the lease ends
    :id: HMD_CLI_NEURONSPHERE_NERD043
    :status: draft
    :links: HMD_CLI_NEURONSPHERE_NERD035, HMD_GOBLINS_NERD004_SPEC006

    Goblin teams deploy a change and run its Robot suites against an
    environment of their own. They should not have to name one, and they
    must never be handed one a person is using. Today:

    * ``env lease acquire --pool`` may answer with ``local``, the default
      pool member and usually a person's long-running environment;
    * the running budget, ``[pool] max_running``, counts only session
      acquires. A run lease on a pool environment that nsctl registered
      for it (``created``) is started by its caller, outside any budget;
    * a run lease leaves its environment running when it ends, and nothing
      stops it.

    So a batch of goblins could deploy into a person's environment, start
    more environments than the machine holds, and leave them running.

    nsctl shall keep two classes of environment:

    * **Long-running** environments are ``local``, named environments and
      session environments. People start, keep and stop them. Nothing
      here changes how they behave.
    * **Ephemeral** environments are provisioned for a lease that asks for
      one. nsctl starts one within the host's running cap and stops it,
      warm, when the lease ends.

    Out of scope:

    * purging automatically. Purge stays a person's ``nsctl env purge``;
    * priority or preemption among waiting leases, which are served in
      arrival order (``HMD_CLI_NEURONSPHERE_NERD035``);
    * cloud environments.

Created 2026-12-12, at the operator's request. On release an ephemeral
environment is stopped and kept warm, not purged. The running cap counts
every environment on the host and only ever holds back ephemeral ones.

Acceptance
----------

* With ``[host] max_running = 2`` and ``local`` running,
  ``env lease acquire --ephemeral --wait`` from two goblins starts one
  ephemeral environment and queues the other. When the first lease is
  released, its environment stops and the second goblin's environment
  starts.
* No ephemeral acquire is ever answered with ``local``, a named
  environment or a session environment.
* A person's ``nsctl env start local`` with the cap already reached
  starts ``local``, warns that the host is over its cap, and stops
  nothing.
* An ephemeral lease whose holder dies stops its environment within the
  lease's TTL.
* An ephemeral acquire with ``--template t`` after an earlier one with
  ``t`` reuses that stopped environment and redeploys only what differs.
* ``go test ./...`` passes.

.. spec:: An ephemeral environment is its own class, never a person's
    :id: HMD_CLI_NEURONSPHERE_NERD043_SPEC001
    :status: draft
    :links: HMD_CLI_NEURONSPHERE_NERD043

    ``nsctl.toml`` gains:

    .. code-block:: toml

       [ephemeral]
       prefix = "eph-"   # names eph-1, eph-2, ...
       size   = 4        # ephemeral environments nsctl may register

    An environment's class is in its name, so nothing else has to record
    it. The ``[ephemeral]`` prefix followed by a number is ``ephemeral``.
    Every other environment is ``long-running``, including ``local``, pool
    members and ``cc-N``. ``env add`` refuses a name with the prefix, a
    pool member may not have it, and ``env list`` shows the class.

    An ephemeral acquire is answered only with an ephemeral environment.
    A pool or named acquire is never answered with one. A person can
    lease one by name to look inside it.

.. spec:: env lease acquire --ephemeral provisions, places and starts an environment within the cap
    :id: HMD_CLI_NEURONSPHERE_NERD043_SPEC002
    :status: draft
    :links: HMD_CLI_NEURONSPHERE_NERD043, HMD_CLI_NEURONSPHERE_NERD035_SPEC005

    ``nsctl env lease acquire --ephemeral [--template <t>] [--repo <path>]...``
    places the lease on:

    1. a free, stopped ephemeral environment last shaped from the same
       template, preferring the one with the fewest redeploys
       (``HMD_CLI_NEURONSPHERE_NERD035_SPEC005``); else
    2. a new ephemeral environment, while fewer than ``[ephemeral] size``
       are registered; else
    3. the closest free, stopped ephemeral environment of another
       template, which is reshaped; else
    4. the queue, with ``--wait``. Without ``--wait`` it fails as a busy
       pool does (exit 3).

    nsctl starts the environment itself, under the lease, inside the
    same placement that checks the host cap (SPEC003). The caller is
    handed a running environment, and ``--json`` reports ``"scope":
    "ephemeral"``, its template and ``"started": true``. One that will not
    start is not handed over: its lease is given back, which stops it, and
    the acquire fails. ``created`` is no
    longer something a caller must act on.

.. spec:: A host-wide running cap counts every environment and holds back only ephemeral starts
    :id: HMD_CLI_NEURONSPHERE_NERD043_SPEC003
    :status: draft
    :links: HMD_CLI_NEURONSPHERE_NERD043, HMD_CLI_NEURONSPHERE_NERD035_SPEC008

    ``[host] max_running`` caps how many of this ``HMD_HOME``'s
    environments may run at once. Every class counts. An environment is
    running as ``HMD_CLI_NEURONSPHERE_NERD035_SPEC008`` defines it.

    * An ephemeral start that would exceed the cap queues with ``--wait``
      and fails without it. The refusal names the running environments
      and the cap.
    * A long-running start is never refused or delayed by the cap: ``env
      start``, ``env apply``, a session acquire, or a named or pool lease.
      When it takes the host past the cap, nsctl prints a warning naming
      the running environments.
    * Nothing is ever stopped or purged to make room.

    ``[pool] max_running`` keeps its meaning for session acquires. Absent
    or 0, ``[host] max_running`` means no cap. The documentation says a
    workstation runs two or three full environments.

.. spec:: An ephemeral environment is stopped, warm, when its lease ends
    :id: HMD_CLI_NEURONSPHERE_NERD043_SPEC004
    :status: draft
    :links: HMD_CLI_NEURONSPHERE_NERD043, HMD_CLI_NEURONSPHERE_NERD035_SPEC006

    An ephemeral lease ends however it ends: release, its holder's death,
    or its TTL lapsing without a renewal. nsctl then stops the
    environment and keeps its state, as a session's end does
    (``HMD_CLI_NEURONSPHERE_NERD035_SPEC006``), which frees its place
    under the cap for the next waiter. A stop that fails is reported, and
    it is retried by the next nsctl command that reads the leases.

    ``nsctl env purge`` lists stopped ephemeral environments among its
    candidates. Nothing purges them unless a person runs it.
