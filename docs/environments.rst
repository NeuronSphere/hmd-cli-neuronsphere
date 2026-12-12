Control Plane and Named Environments
=====================================

A local NeuronSphere is one shared **control plane** plus N named
**environments**. This is what allows several local NeuronSpheres to run on the
same machine: previously every container published a fixed host port, so a
second stack collided immediately.


.. note::

   Everything on this page describes the environment registry and manifests as
   the ``hmd`` CLI uses them. :doc:`reference/commands` reads and writes the same registry
   and the same manifest format, so an environment created by one front end is
   usable from the other.

Topology
--------

.. code-block:: text

    control plane          compose project local_neuronsphere-<hash>
      hmd_proxy            nginx — the ONLY container with published ports
      floci                THE Floci — every account lives in this one container
                           account 000000000000
                             hosts ms-deployment, ms-naming, artifact-lib
                           account 000000000001  ("local")   + k3s ns-local-<hash>
                             hosts ms-dbaccount + that env's HMDMS Lambdas
                           account 000000000002  ("dev2")    + k3s ns-dev2-<hash>

      floci-rds-<opaque>       postgres  (RDS instances, one per account,
                               aliased hmd_db / hmd_db-<env>)
      floci-neptune-<opaque>   gremlin-server  (only where a BOM needs a graph,
                               aliased global-graph / global-graph-<env>)

    env "local"            compose project ns-<hash>-env-local
                           (no containers of its own)

    env "dev2"             compose project ns-<hash>-env-dev2

Each environment is a self-contained emulated AWS account: its own account inside
the shared Floci, its own EKS/k3s cluster, its own Postgres, optionally its own
graph, and its own ``hmd-ms-dbaccount`` — mirroring the cloud, where every
account carries its own dbaccount, RDS and Neptune.

The graph is **provisioned lazily**. It used to run as a JanusGraph compose
container in every environment plus one in the control plane, whether or not
anything read it — and nothing in the control plane ever did, since
ms-deployment, ms-naming, artifact-lib and dbaccount are all Postgres-only. It
is now a Floci Neptune cluster deployed by ``hmd-inf-neptune``, added to the BOM
only when an entry declares a ``database.neuronsphere.io/graph-database``
dependency (``graph-db`` for Trino, ``neptune-db`` for Transform). A default
``up`` runs no graph at all. ``HMD_LOCAL_NEURONSPHERE_ENABLE_GRAPH=false``
suppresses it even when something asks.

Floci backs the cluster with the same ``hmd-img-gremlin-server`` image the
compose service used, so consumers are unchanged: they still address
``ws://global-graph:8182/gremlin``. Three of its behaviours are worth knowing:

* Its Gremlin **proxy is not restored after a Floci restart** — connections are
  reset while the backend container serves normally. So every recorded endpoint
  is the container's DNS alias on 8182, never ``DBCluster["Endpoint"]``.
* Floci **stops the container but never restarts it**, unlike RDS, so ``up``
  restarts it explicitly. It has to: ``hmd-inf-neptune``'s deploy is idempotent,
  so once the cluster record exists the deploy node is a no-op and spawns
  nothing, while the record keeps reporting ``available`` with nothing serving
  behind it. ``floci_deployer.ensure_neptune_running`` is what reconciles the
  two — called by the ``control-plane-graph-alias`` bootstrap node for the
  control plane, and by ``_alias_environment_graph`` for an environment.
* Floci **mounts no volume**: the graph lives in the container's writable layer,
  written by a shutdown hook on ``graph.close()``. Stopping must therefore be
  graceful — a ``docker kill`` loses the graph with no error and no file — and
  ``down --purge`` removes the container deliberately.

Postgres is that mirror taken literally: it is a **Floci RDS instance deployed by
``hmd-postgres-rds``** — the same RepoClass the cloud uses, with a
``src/local/cdktf`` overlay swapping the Aurora-on-a-VPC stack for a plain
``aws_db_instance`` — rather than a compose container. The control plane's is
deployed by its bootstrap DAG (see :doc:`modes`) and each environment's by the
first phase of its own changeset, so a ``database-instance`` dependency resolves
against a Resource that a real deploy produced.

Floci names the container it spawns opaquely and finds it by label, so the CLI
gives it the canonical network alias — ``hmd_db`` for the control plane,
``hmd_db-<env>`` for an environment. That is what keeps every consumer
unchanged, and keeps the port at 5432 rather than routing through Floci's
7001-7099 RDS proxy range, which is not re-established after a Floci restart.

There is exactly **one Floci container**. Floci isolates accounts internally,
resolving which one a request belongs to from the SigV4 access key id it is
signed with — a 12-digit access key *is* the account — and namespacing every
storage-backed service (S3, DynamoDB, SQS, Lambda, Secrets Manager, IAM, EKS,
RDS) beneath it. The CLI never relies on an ambient ``$AWS_ACCESS_KEY_ID`` for
this: ``floci_deployer.FlociTarget.access_key_id`` carries the account for every
call, and is threaded through the boto3 client factory, the projectbuilder
containers that run deploy nodes, and the External Secrets operator's chart
values. Signing with the wrong key does not fail — it quietly reads and writes
another account.

A browser or a Robot suite reaching a service through ``hmd_proxy`` never signs
anything, so nginx supplies the credential scope itself: every environment route
sets ``Authorization`` to ``AWS4-HMAC-SHA256 Credential=<account>/…`` before
proxying to Floci. Floci does not verify the signature, so the scope alone is
enough — but it *is* required, because ``proxy_pass`` issues an unsigned request
and an unsigned API Gateway invocation resolves in Floci's default account,
where the environment's REST API does not exist. The 404 that follows is
indistinguishable from a route that was never wired.

That leaves the caller's own bearer token nowhere to go, so **environment routes
relocate it to ``X-NS-Authorization``**. ``hmd-lib-auth``'s ``auth_token()``
reads that header back whenever ``Authorization`` holds a credential scope, and
``hmd-base-service`` binds it as a route parameter so
``OperationEvent.access_token`` gets the token rather than the scope. Nothing
changes in the cloud: the header does not exist there and ``Authorization`` is
never a credential scope, so neither fallback can fire.

Control-plane routes are the exception, and deliberately untouched — the control
plane *is* Floci's default account (``000000000000``), so an unsigned call
already resolves there and a bearer token reaches the service in
``Authorization`` unchanged.

This is also a compatibility floor, and a sharp one. A service image built on
``hmd-ms-base`` older than **0.2.282** parses the credential scope as a bearer
token inside ``hmd-base-service``'s ``UserMiddleware`` -- middleware, so outside
any route's error handling -- and returns a **500 with no body on every
request**, authenticated or not. ``0.2.280`` relocates the caller's credential
and ``0.2.282`` adds the guard that stops the crash; only the second is enough,
because the crash is in middleware rather than in a route.

Recognising it costs nothing once you know the shape: ``hmd-ms-base`` registers
only ``/api/...`` and ``/apiop/...``, so a healthy service answers **404** at
``http://localhost/<env>/<service>/`` and only a broken one answers 5xx. That is
what ``nsctl doctor`` reports and what ``nsctl env apply`` checks before the
first node that calls a service. It is never an authentication problem: no local
command sends a credential, and signing in changes nothing.

The account selector has to occupy ``Authorization`` because Floci offers no
other way to name it for an API Gateway **v1** REST API, which is what
``hmd-lib-cdktf-factories`` deploys. Floci's ``AccountContextFilter`` reads the
account from that header alone, and its one credential-free alternative — the
``{apiId}.execute-api.{region}`` virtual host, which pins the account from the
API's owner — covers v2 HTTP APIs only. If Floci grows the same owner lookup for
v1, the relocation can be deleted and the token can stay where it belongs.

Because every environment has its own Postgres, **database and user names are
identical across environments** (``hmd_ms_transform`` and friends). Nothing is
renamed; a repo's BOM entry reads the same in every environment.

Commands
--------

.. warning::

   Every command in this section belongs to the Python ``hmd neuronsphere``
   CLI, which is **deprecated and no longer supported**. The ``nsctl``
   equivalents are in :doc:`reference/commands`; ``nsctl env start`` replaces
   ``hmd neuronsphere up``.

.. code-block:: bash

    hmd neuronsphere up                     # control plane + the default env
    hmd neuronsphere up --env dev2          # control plane + dev2

    hmd neuronsphere env create dev2        # new account + cluster + Local BOM
    hmd neuronsphere env create dev2 --manifest ./dev2.yaml
    hmd neuronsphere env list
    hmd neuronsphere env status dev2
    hmd neuronsphere env plan --env dev2    # what `up` would add/change/destroy
    hmd neuronsphere env plan --env dev2 --dry-run   # and what each would create/delete in Terraform
    hmd neuronsphere env show --env dev2    # the resolved change_set definition
    hmd neuronsphere env use dev2           # change the default
    hmd neuronsphere env delete dev2

    hmd neuronsphere up --env dev2 --upgrade   # deploy additions and changes
    hmd neuronsphere up --env dev2 --prune     # destroy what is no longer declared

    hmd neuronsphere down --env dev2        # stop one env; others keep running
    hmd neuronsphere down                   # stop every env, then the control plane

``--env`` is accepted by ``up``, ``down``, ``status``, ``plan``, ``show``,
``route-service``, ``db-provision`` and ``db-register``. When omitted it
resolves in this order: ``$HMD_LOCAL_ENV``, the registry's default environment,
then ``local``.

``plan --dry-run`` goes one level deeper than ``plan`` (hmd-ms-deployment NERD0011). It applies
the entries ``up --upgrade`` would add or redeploy as a **dry-run** changeset and runs each in a
projectbuilder container exactly as it would deploy, except that ``hmd deploy --dry-run`` plans
instead of applying. Every CDKTF instance reports what it would create, update, delete and
replace, every delete and replace by address, plan-policy violations, and whether the plan is
exact or approximate (a new instance, or one whose dependencies are changing too). Other tools
cannot preview and are not run, nor is a ``src/local/deploy_local.sh`` override. Nothing is
applied, no Resource is submitted and no reconcile snapshot is written, so the entries are still
pending for the real ``up --upgrade``. Each plan runs in a temporary copy of the repo and its
files (``summary.json``, ``tfplan.json``, ``cdk.tf.json``) are kept under the environment's state
dir at ``plans/<repo instance deployment id>/<instance>/``. ``--json`` prints the deployment
service's ``get_dry_run_report``.

Stopping vs. purging
~~~~~~~~~~~~~~~~~~~~

``down`` without ``--purge`` is a **stop**, not a teardown. Containers are
stopped rather than removed, the environment's k3s cluster is stopped rather
than deleted, and the Docker network stays. The deployment graph in PostgreSQL,
the registry's ``csd_nid`` and ``k3s_uid``, and the applied-changeset snapshot
all survive, so the next ``up`` reconciles rather than redeploying.

As of Floci 1.7.0 the k3s cluster's datastore survives a plain ``down`` as well:
the ``floci-eks-<cluster>`` container and volume are re-adopted on restart rather
than torn down, so the ``kube-system`` UID is unchanged and ``up`` takes the true
fast path. The applied-changeset snapshot's Helm-release cross-check remains as a
safety net for the cases where the cluster genuinely is replaced -- see
:doc:`modes`.

``down --purge`` destroys instead: it deletes the k3s cluster *and* its
``floci-eks-<cluster>`` volume, removes the containers and the Docker network,
deletes ``$HMD_HOME/.cache/environments/<slug>/``, and clears the environment's
bootstrap marker. The next ``up`` then runs the full two-phase bootstrap. Note
that a whole-stack ``--purge`` also drops ms-deployment's graph for *every*
environment; ``--env <name> --purge`` scopes it to one.

Declaring an environment
------------------------

An environment's contents can be **declared** in a manifest at
``$HMD_HOME/environments/<name>.yaml`` (``.yml`` and ``.json`` work too;
``HMD_LOCAL_ENV_MANIFEST`` overrides the lookup). The manifest says which
plugins to enable and which extra repo instances to deploy; ``up`` compiles it
into a ``hmd_lang_deployment.change_set`` definition and reconciles the
environment against it.

.. code-block:: yaml

    version: 1
    name: dev2

    # Allow-list of entry-point names in the
    # `hmd_cli_neuronsphere.get_local_bom_entries` group. Listing the key at all
    # switches this environment to strict mode: only these plugins contribute.
    plugins:
      - ns-telemetry
      - ns-trino

    # Optional configuration handed to a plugin's contributor callable.
    plugin_config:
      ns-telemetry:
        profile: minimal

    # Extra repo instances, on top of what the plugins contribute.
    repos:
      - instance_name: my-api
        repo_class_name: hmd-ms-myapi
        source:
          type: local        # only `local` today; `artifact` is reserved
          path: null         # default: $HMD_REPO_HOME/<repo_class_name>
        version: null        # default: the bundled artifact's version
        instance_configuration: {}
        dependencies:
          eks-cluster: eks-cluster

An environment with **no** manifest behaves exactly as it did before manifests
existed: the built-in Local BOM plus every installed plugin package, with no
reconcile plan and no pruning.

Naming a plugin that is not installed is an error, not a warning — silently
dropping it would silently shrink the declared state, and under ``--prune``
that means silently destroying what was dropped.

Version resolution
------------------

Every repo instance deploys at some ``repo_class_version``. It is resolved
**artifact-first**: the version that ships with the plugin package wins, and a
local working tree is used only when you ask for it. A published artifact is a
reproducible, resolvable version; a working tree is a work in progress.

.. list-table::
   :header-rows: 1
   :widths: 10 40 50

   * - #
     - Source
     - When it applies
   * - 1
     - ``HMD_LOCAL_VERSION_<REPO_CLASS>`` set to a version
     - An explicit pin; wins over everything.
   * - 2
     - The working tree's ``meta-data/VERSION``
     - Only with an override set (see below).
   * - 3
     - The bundled artifact's ``meta-data/VERSION``
     - The unpacked build output shipped inside the plugin package.
   * - 4
     - The declared ``version:``
     - From this manifest, or from a plugin's BOM contributor.
   * - 5
     - The working tree's ``meta-data/VERSION``
     - Last resort, with a warning, when there is neither an artifact nor a
       declared version — a repo is better identified by its own tree than by
       the ``0.1.0`` sentinel.

The repo's ``dependencies`` and ``default_configuration`` are read from
wherever the version came from, so a registered ``RepoClassVersion`` always
describes one build rather than a mix of two.

Overriding with your working tree
~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~

.. code-block:: bash

    # One repo, from your checkout
    export HMD_LOCAL_VERSION_HMD_MS_MYAPI=local

    # One repo, pinned to an exact version
    export HMD_LOCAL_VERSION_HMD_MS_MYAPI=1.2.3

    # Every repo, from your checkouts
    export HMD_LOCAL_NEURONSPHERE_PREFER_LOCAL_VERSIONS=true

    # ...except this one, which stays on its artifact
    export HMD_LOCAL_VERSION_HMD_INF_TRINO=false

The repo-class name is upper-cased with ``-`` replaced by ``_``, so
``hmd-inf-ext-secrets`` becomes ``HMD_LOCAL_VERSION_HMD_INF_EXT_SECRETS``.

Note that ``source.path`` says *where* a repo's tree is, not that the tree's
version wins — it selects which tree is read, and the tiers above still decide.

**The override moves the code too, not just the number.** The same rule decides
which directory a repo deploys from: the bundled artifact is mounted and
deployed by default, and your checkout only under an override, so a deploy
always runs the build it is registered as. Without the override a checkout at
``2.3.5`` is *not* what deploys — the bundled ``2.3.4`` is. Set
``HMD_LOCAL_VERSION_<REPO_CLASS>=local`` for the repo you are developing and
your edits deploy again, under your tree's version. ``up`` warns whenever a
checked-out tree is being passed over, and names the variable that selects it.

The same applies to the Helm charts installed on the local k3s cluster: an
operator's chart comes from its bundled artifact unless that repo has a local
version override.

Bundled artifacts are discovered in the ``external/`` directory of this package
and of every installed plugin package, keyed by the ``name`` in each artifact's
``meta-data/manifest.json``. A plugin that keeps its artifacts elsewhere can
point at them with ``HMD_LOCAL_NEURONSPHERE_ARTIFACT_ROOTS`` (``:``-separated).

When two packages bundle the same repo class, **the higher version wins** and
``up`` warns, naming the copy it shadowed. Ownership of a repo class moves
between packages, and until the old owner drops its ``pre_build_artifacts``
pin both copies ship; resolving to the older one would register a
``RepoClassVersion`` whose ``manifest.json`` dependencies no longer match the
BOM entry naming its roles, which ``apply_changeset`` rejects outright.

Reconciling
-----------

Every ``up`` on an already-bootstrapped environment prints a plan:

.. code-block:: text

    Reconcile plan: +1 add, ~1 change, -1 remove, 6 unchanged
      - otel-collector (declared no longer; destroy)
      + my-api (hmd-ms-myapi@2.3.4)
      ~ clickhouse (hmd-inf-clickhouse@0.4.1; configuration changed)

Printing is unconditional; acting is not.

.. list-table::
   :header-rows: 1

   * - Category
     - Meaning
     - Applied by
   * - ``+ add``
     - Declared, but not ``DEPLOYED`` in the graph (new, or a previous failure)
     - ``--upgrade``
   * - ``~ change``
     - Deployed, but its version or configuration no longer matches
     - ``--upgrade``
   * - ``- remove``
     - Deployed, but no longer declared (plugin disabled, repo entry deleted)
     - ``--prune``

Within one ``up``, destroys run **before** deploys: a removed instance may still
hold a Helm release name or a Resource that an added entry is about to claim.

Two safety rules govern ``--prune``:

- Core instances (``local-neuronsphere``, ``local-databases``) are created by
  the bootstrap, never declared, and are never candidates for removal.
- ``destroy_from`` is a *starting point*: ms-deployment destroys everything
  downstream of it. Before destroying anything the CLI asks for the closure via
  a dry run, and if it includes an instance the environment still declares, the
  whole prune is refused with those names listed. Remove them from the manifest
  too, or keep the instance they depend on.

Drift is detected against a snapshot of the last successfully applied
definition, written to
``$HMD_HOME/.cache/environments/<name>/applied-changeset.json``. An environment
with no snapshot — one bootstrapped before this feature — reports its deployed
entries as *unchanged* rather than proposing a wholesale redeploy. Only entries
that actually deployed are recorded, so a failed one stays eligible for retry.

Addressing
----------

``hmd_proxy`` is the single ingress. Control-plane services keep their
historical **unprefixed** paths, so existing tooling and test suites are
unaffected; environment services are **prefixed** with the environment name:

.. list-table::
   :header-rows: 1
   :widths: 45 55

   * - URL
     - Serves
   * - ``http://localhost/hmd_ms_deployment/``
     - control-plane ms-deployment
   * - ``http://localhost/hmd_ms_naming/``
     - control-plane ms-naming
   * - ``http://localhost/hmd_ms_artifact_lib/``
     - control-plane artifact-lib
   * - ``http://localhost/<env>/<service>/``
     - that environment's services
   * - ``http://<app>.ns.local/``
     - that environment's Ingress-exposed UIs (Airflow, Argo, Superset)
   * - ``http://localhost:4566``
     - control-plane Floci (nginx ``stream``)
   * - ``http://localhost:19003``
     - the Deployment GUI
   * - ``localhost:<19000+4n+1>``
     - environment *n*'s Trino
   * - ``https://localhost:<19064+n>``
     - environment *n*'s k3s API server (what its kubeconfig points at)

The arithmetic is an *address*, not a reservation. The same environment name
lands on the same ports across machines and re-creations, and nothing is bound
until something is actually there to answer: an environment with no cluster
publishes nothing at all, and one without a Trino coordinator publishes only its
k3s API.

``hmd_proxy`` publishes **four** host ports and no range — the HTTP port, the
Floci stream, the Deployment GUI and the resolver's UDP listener — each of which
exists for the life of the control plane. Everything per-environment is published
by that environment's own ``hmd_router-<slug>-<hash>`` container, created with it
and recreated when its port set changes.

That split is not tidiness. A compose ``ports:`` list is static, so a port that
was not published can only be added by recreating the container — and
``hmd_proxy`` is what every service route passes through, including the route an
in-flight deploy is using to reach ms-deployment. Recreating it to add a port
would cut the deploy that asked for the port, which is exactly when a new port
appears, because deploying ``hmd-inf-trino`` is what makes a coordinator exist.
Recreating an environment's own router interrupts a ``kubectl`` session or a
Trino client against that one environment, and nothing else.

It used to be a band: ``19000-19079`` published up front, 16 environments × 4
slots plus 16 k3s ports. Of those eighty, **47 could never carry a listener** --
the Floci slot has none by design, and the graph and spare ports were read by
nothing.

The k3s API is streamed through ``hmd_proxy`` rather than reached on the port
Floci publishes on the ``floci-eks-*`` container directly. Docker re-creates
that container's port forward every time ``down``/``up`` restarts it, and a
re-created forward silently truncates writes past roughly one MTU — which eats
the 1449-byte post-quantum TLS 1.3 ClientHello that kubectl and OpenSSL now send
by default, hanging the handshake with ``net/http: TLS handshake timeout``
against a cluster that is perfectly healthy. (``curl`` on macOS is LibreSSL,
sends a small hello, and connects — so the API looks reachable when probed by
hand.) Going through ``hmd_proxy`` avoids that forward entirely.

Databases are deliberately **not** reachable from the host. Use
``docker exec hmd_db-<env> psql -U postgres``.

Two kinds of service are routed under ``/<env>/``. Services this CLI deploys as
Lambdas are named after the plugin (``/local/hmd_ms_dbaccount/``). Services the
deployment DAG deploys are named after their **repo instance**
(``/local/transform/``), and their routes are discovered from the environment's
Floci *after* the DAG has run — which is also the only way to learn the real
API Gateway stage name, since a CDKTF stage is not called ``local``. Use
``hmd neuronsphere route-service <repo>`` to (re-)add one by hand.

UIs are reached the way the cloud reaches them: through the chart's own
``Ingress``. Locally the ingress controller is the k3s Traefik, configured to
answer to the cloud's ``alb`` ingress class so charts deploy unmodified, and
``hmd_proxy`` fronts it.

The hostname carries the environment as its own label, and the default
environment has none::

    airflow.ns.local        the default environment
    airflow.dev2.ns.local   the environment `dev2`

``hmd-cli-helm`` renders ``alb.hostname`` with the literal ``local`` in *every*
environment, through ``--set``, which beats any values file -- so every
environment's charts ask for the same hostname. Rather than change
``hmd-cli-helm``, the deployed ``Ingress`` object's host is rewritten at start
time, beside the rewrite that already absorbs the ALB path dialect and for the
same reason: it is what lets a cloud chart deploy unmodified.

Each environment then owns a wildcard vhost of its own -- ``*.ns.local`` for the
default, ``*.<env>.ns.local`` for the rest. They cannot collide, because nginx
prefers the longest wildcard: a name under ``dev2`` matches
``*.dev2.ns.local`` before ``*.ns.local``. Before this, two environments
deploying ``airflow`` claimed one hostname between them and only the default
environment's vhost was ever written, so a second environment's UIs were
unreachable by name at all.

A UI is **not** served on a host port. That was tried and withdrawn (NERD025
SPEC001): a port costs a rewritten ``Host`` header, which ``proxy_redirect``
patches for redirects and cannot patch for an absolute URL inside a page, and
it diverges from how the cloud reaches the same chart.

Making the hostname resolve is one step for the whole suffix, wildcard
included, via ``nsctl dns install`` — see :doc:`proposals/NERD026_Local_Name_Resolution`.
``/etc/hosts`` has no wildcards, so it can only ever name UIs that already
exist.

How cloud charts work unmodified
--------------------------------

Inside each environment's k3s cluster, CoreDNS maps the canonical hostnames to
that environment's own containers:

.. list-table::
   :header-rows: 1
   :widths: 45 55

   * - name in-cluster
     - resolves to
   * - ``neuronsphere``, ``neuronsphere-workload``
     - the one ``floci`` (which account is selected by the caller's credentials,
       not by this name)
   * - ``hmd_db``
     - ``hmd_db-<env>``
   * - ``global-graph``
     - ``global-graph-<env>``
   * - ``neuronsphere-control``
     - the control-plane Floci
   * - ``hmd_proxy``
     - the control-plane proxy

So a chart's unmodified ``AWS_ENDPOINT_URL=http://neuronsphere:4566``, its JDBC
URL against ``hmd_db`` and its Gremlin endpoint on ``global-graph`` are all
automatically scoped to that environment's account and databases.

How environments are modelled in ms-deployment
-----------------------------------------------

Each named environment gets its **own** ``hmd_lang_deployment.environment``
entity, whose ``type`` **is** the environment name — ``type`` is the
Environment's business id and the only field ms-deployment resolves an
environment by (``get_valid_environment``, ``apply_changeset`` and
``destroy_deploymentset`` all match on it, and the first two assert or index a
single result). A local ``dev2`` is therefore typed ``dev2``, exactly as a cloud
environment is typed ``dev`` or ``prod``; the default environment keeps
``type: local`` because its name *is* ``local``. The deployment set an
environment's changesets are applied through names that same type, and its
``deployment_id`` is the environment name as well.

Since ``repo_instance`` is unique by name *per Environment*, ``project-bucket``
in ``dev2`` is a different instance than ``project-bucket`` in ``local`` — which
is why no BOM entry needs renaming.

The corollary is that any lookup by instance name alone is ambiguous once a
second environment exists. ``find_core_deployment_node`` and
``_repo_instance_status`` therefore filter by ``deployment_id``; see
``test_bom_env_scoping.py``.

Because the environment name is also the ``--environment`` a generated deploy
script runs with, it is the environment component of every
``make_standard_name`` the deploy produces. The CLI passes the same name when it
seeds the admin DB secret and tags core Resources, so producer and consumer
agree on the name in every environment, not just the default one.

Run leases and the pool
-----------------------

Several sessions deploying into one environment at once undo each other's work.
A **run lease** gives one run (a deploy, a test suite, a verify) exclusive use
of an environment until it releases it.

- ``nsctl env lease acquire [name]`` leases the named environment (default:
  ``HMD_LOCAL_ENV``, then the registry default). With ``--pool`` it leases the
  free pool environment that needs the least redeploying for ``--for``, an
  environment manifest of what the run will deploy. Ties go to the environment
  released most recently, whose deployed state is warmest.
- With every pool environment leased, ``--wait`` queues the run, and runs are
  served in arrival order. Without ``--wait`` the command fails and says who
  holds what.
- ``renew`` and ``release`` take the lease's token (``--token``, or
  ``NSCTL_LEASE_TOKEN``). ``list`` shows holders and the queue, never tokens.
- A lease ends on release, when its TTL (``--ttl``, default 10m) passes without
  a renew, or when the process it watches (``--pid``, default the caller's
  parent) exits. A session killed mid-run therefore never wedges the pool.
- While an environment is leased, every command that changes it refuses anyone
  but the holder: ``env start``, ``apply``, ``stop``, ``purge`` (a bare
  ``purge`` refuses if *any* environment is leased), ``delete``, ``instance add``,
  ``remove`` and ``import``, ``stack add`` and ``remove``, and ``bom import``.
  The holder passes its token with ``--lease-token`` or ``NSCTL_LEASE_TOKEN``.
  ``--ignore-lease`` proceeds anyway and says whose lease it ignored. Read-only
  commands and ``--dry-run`` are never refused.

Run leases cover one run, so a small warm pool serves many runs. The pool is
configured in ``nsctl.toml``:

.. code-block:: toml

   [pool]
   size = 3                 # default 2
   members = ["local"]      # default ["local"]
   session_ttl = "8h"       # default 8h; a session lease's TTL
   max_running = 2          # default 0, no cap; running pool environments

Environments beyond ``members`` are registered on demand as ``cc-1``,
``cc-2``, … until the pool reaches ``size``. A lease on a newly registered one
reports ``created``, and it must be started before anything is deployed into it.

Lease state lives in ``$HMD_HOME/leases``. Older nsctl binaries reject an
``nsctl.toml`` that contains ``[pool]``.

Session leases
~~~~~~~~~~~~~~

A **session lease** holds an environment for a whole working session -- one
person, or one coding agent, iterating on one environment for hours -- instead
of for one run:

.. code-block:: bash

   eval "$(nsctl env lease acquire --session --pool --wait --shell)"

- ``--shell`` prints ``export NSCTL_LEASE_TOKEN=<token>`` followed by what
  ``nsctl env vars`` prints for the leased environment, and nothing else (see
  `Client variables`_). Every later ``nsctl`` in the shell then targets the
  leased environment and gets past its lease without flags, and ``hmd bender``,
  which reads ``HMD_DID``, ``HMD_ACCOUNT`` and the network, tests it.
- Its TTL is ``[pool] session_ttl`` (default ``8h``), renewed with
  ``nsctl env lease heartbeat``, which needs only the token.
- ``--pid`` defaults to the session's process: the nearest ancestor named
  ``claude`` (a Claude Code session runs each command in a shell that exits
  with it), else the caller's parent -- a person's interactive shell.
- Inside a session, a run lease -- ``acquire`` bare, naming the session's
  environment, or with ``--pool`` -- is answered with the session's own lease,
  marked ``nested``, so scripts written for run leases work unchanged. A run
  that names a *different* environment contends for it as usual.
- ``release`` leaves a session lease in place, says so and exits zero, because
  a nested run holds the same token. ``release --session`` ends it.
- **A session's end stops its environment**, keeping its state for the next
  session to reuse warm. That covers ``release --session``, an expired TTL, and
  the death of the session's process. Whichever nsctl command notices first
  runs the stop, and reports it on stderr. Meanwhile the environment shows as
  held by the stop. ``--keep-running`` on ``acquire --session`` or
  ``release --session`` skips the stop. Nothing is ever purged on a session's
  end: ``env purge`` is the only teardown.
- ``nsctl env lease whoami`` shows the lease the token holds: environment,
  scope, holder, expiry and where its routes are served.

With ``--template`` and ``--repo`` a session acquire also shapes and starts its
environment:

.. code-block:: bash

   eval "$(nsctl env lease acquire --session --pool --wait --shell \
       --template telemetry --repo ~/src/hmd-inf-clickhouse)"

1. The template and repositories are composed as ``env add --template --repo``
   composes them (see `Composing an environment`_), before any lease is taken.
2. With ``--pool`` the session goes to the free environment of the same template
   that needs the least redeploying, avoiding one where another session's
   working trees are still declared.
3. The lease is printed. Then, with progress on stderr, missing artifacts are
   fetched (``--no-pull`` skips it), the composition is written as the
   environment's manifest (keeping its recorded substrate) and ``env start``
   brings it up (``--no-start`` stops before this).
4. If bring-up fails the command exits non-zero but the lease is kept: fix the
   cause and run ``nsctl env start``, which starts what is down and ends
   with an apply.

Instances the previous holder declared that this session does not are left
deployed and reported, never torn down; ``env purge`` resets an environment.

``[pool] max_running`` caps how many pool environments run at once. A
workstation holds two or three full environments. A session acquire that
would start one more is refused, or queued with ``--wait``, and the error names
the environments using the budget. Nothing is stopped to make room.
"Running" means held by a session lease, or with any container up -- one left
with ``--keep-running`` counts. Taking an environment that is already running,
and an acquire that starts nothing (``--no-start``, a run lease), are never
refused by the budget.

Ephemeral environments
~~~~~~~~~~~~~~~~~~~~~~

An **ephemeral environment** is one nsctl provisions for a lease that asks for
one, such as a goblin team's deploy and Robot run, and stops when the lease
ends (NERD043). It is never one a person keeps:

.. code-block:: bash

   eval "$(nsctl env lease acquire --ephemeral --wait --shell)"
   eval "$(nsctl env lease acquire --ephemeral --wait --shell --template base --repo .)"

.. code-block:: toml

   [ephemeral]
   prefix = "eph-"   # default; names eph-1, eph-2, ...
   size   = 2        # default; how many may be registered

   [host]
   max_running = 3   # default 0, no cap; environments of any class

- Environments are of two classes, and ``env list`` shows which. **Ephemeral**
  ones are named with the ``[ephemeral]`` prefix and a number. **Long-running**
  ones are every other: ``local``, named environments, pool members and
  ``cc-N``. An ephemeral acquire is answered only with an ephemeral environment.
  A pool or named acquire is never answered with one, and ``env add`` refuses a
  name with the prefix. A pool member may not have the prefix either.
- An ephemeral acquire reuses a free, stopped one of the same template (fewest
  redeploys first). Failing that, it registers a new one while fewer than
  ``size`` exist, and failing that it reshapes one of another template. With
  none free, it queues with ``--wait`` and otherwise exits 3.
- **nsctl starts it before handing it over**, with progress on stderr, and the
  lease reports ``"scope": "ephemeral"`` and ``"started": true``. With
  ``--template``/``--repo`` it is shaped as a session's is. An environment that
  will not start is not handed over: its lease is given back and the acquire
  fails.
- **``[host] max_running`` caps how many environments run at once on this
  ``HMD_HOME``, counting every class.** Only an ephemeral start is held back by
  it. A person's ``env start``, a session acquire, and a named or pool lease are
  never refused. When one takes the host past the cap, nsctl prints a warning
  naming what runs. Nothing is ever stopped to make room. ``[pool] max_running``
  keeps its meaning for session acquires.
- **An ephemeral lease's end stops its environment, warm.** That covers a plain
  ``release`` by its token, the death of its holder, and a TTL that lapsed
  without a ``renew``. Its state is kept for the next lease of the same shape.
  Nothing purges it automatically: ``env purge`` lists stopped ephemeral
  environments among its candidates.

Client variables
~~~~~~~~~~~~~~~~

``nsctl env vars [<env>]`` prints the variables a client needs to reach an
environment (NERD042). These are the values every deploy into it is given: its
account, deployment id, region, customer code, and its services and cluster as
seen from its Docker network. To them it adds ``HMD_LOCAL_ENV``, ``HMD_ACCOUNT``
and ``HMD_LOCAL_DOCKER_NETWORK``. They come from the same function the deploy
runner uses, so a client that reads its usual variables reaches that
environment and no other:

.. code-block:: bash

   eval "$(nsctl env vars eph-1 --shell)"; hmd bender
   nsctl env vars --json   # adds bom_digest: what was last applied there

Every value comes from the registry, so a stopped environment answers too.
``bom_digest`` is a SHA-256 over each applied instance's entry hash and
working-tree digest, and is absent before anything is applied. A test result
that records it says what it ran against.

Cleaning up the pool
~~~~~~~~~~~~~~~~~~~~

Stopped pool environments keep their state, so a later session reuses them warm.
Nothing removes them for you. ``env lease list`` shows each free pool-created
environment with how long it has been idle, its template and any working trees
it still declares. ``env purge`` selects stale ones when you decide to reclaim
the space:

.. code-block:: bash

   nsctl env purge --idle 72h --dry-run   # what would go
   nsctl env purge --idle 72h --yes
   nsctl env purge --keep 2 --yes         # all but the two most recently used

- Only pool-created environments (``cc-N``) that hold no lease are candidates.
  Configured ``[pool] members``, any other environment and the control plane
  never are. A selector never falls through to bare ``purge``'s
  purge-everything.
- An environment that has never been released has no idle age and is not
  selected. ``--idle`` and ``--keep`` together select what both select.
- Without ``--yes`` the selection is printed and nothing is purged. There is no
  prompt.
- Each environment is held under a lease while it is torn down, so no session
  is handed it halfway through.

Templates
---------

A **template** is an environment manifest kept under a name in
``$HMD_HOME/templates/<name>.yaml``: the shape an environment for some kind of
work starts from -- ``analytics`` for Trino and Airflow, ``telemetry`` for the
OpenTelemetry collector and ClickHouse. It has the environment manifest's schema
and validation; nsctl ships none.

.. code-block:: bash

   nsctl template add telemetry --stack observability --profile full
   nsctl template add analytics --from-env dev
   nsctl template add warehouse ./warehouse.yaml
   nsctl template list
   nsctl template show telemetry
   nsctl template remove warehouse

- ``--stack <ref>`` plans the stack exactly as ``nsctl stack add`` does, but
  into an empty manifest, and stores the result: its instances at their pinned
  versions, from their artifacts, and its stack record. The stack is fetched
  then, so starting from the template later needs no network.
- ``--from-env <env>`` copies an environment's manifest, minus the instances it
  declares ``source: {type: local}`` -- working trees, which belong to whoever
  was editing them. It names what it left out.
- Adding over an existing template needs ``--force``.

Composing an environment
~~~~~~~~~~~~~~~~~~~~~~~~

``env add`` composes an environment from a template and the repositories you are
editing:

.. code-block:: bash

   nsctl env add work --template telemetry \
       --repo ~/src/hmd-inf-clickhouse --repo ~/src/hmd-inf-otel-collector

Each ``--repo`` is planned as ``--from-repo`` plans one -- deployed from its
working tree, with its lock's companions at their pinned versions -- on top of
what is already composed:

- What the composition already provides is **shared**, not declared twice: a
  companion of the same name and class, or a producer of a role's resource type.
- A repository you are editing **replaces** the one instance of its class the
  template or another repository declares, keeping its name, so whatever
  depended on it now depends on your working tree.
- An instance name already used by a different class is an **error** naming
  both; rename one with ``--name``. ``--profile`` and ``--name`` apply to every
  ``--repo``.

The manifest records ``template: <name>``. ``--from-repo`` and ``--repo`` do not
mix: ``--from-repo`` is the one-repository form.

Registry and state
------------------

The registry lives at
``$HMD_HOME/.cache/neuronsphere/environments.json`` and records each
environment's identity: name, account id, container names, compose project, k3s
cluster, kubeconfig path, port slot and bootstrap state. Every derived value is
computed once at create time and then persisted, so changing a derivation rule
later cannot orphan running containers.

Per-environment data lives under
``$HMD_HOME/.cache/environments/<name>/`` (``floci/data``,
``postgresql/data``, ``graph_db``, ``k3s/kubeconfig``). Control-plane state
stays at its historical ``$HMD_HOME/{floci/data,postgresql/data,graph_db}``
paths, so upgrading an existing install moves no data.

Upgrading an existing install
-----------------------------

The first ``up`` after upgrading migrates a pre-multi-environment
``$HMD_HOME`` into a ``local`` environment marked ``legacy_layout``: the
control-plane Floci, Postgres and JanusGraph *are* that environment's, and the
k3s cluster keeps the name Floci already spawned its container and volume under.
Nothing is redeployed. The visible changes are that ``5432`` and ``8182`` are no
longer published, and that ``4566`` now arrives via ``hmd_proxy``.

Fresh ``$HMD_HOME`` s always get the split layout.

Upgrading PostgreSQL
~~~~~~~~~~~~~~~~~~~~

Floci recreates an RDS instance's container from the **current**
``FLOCI_SERVICES_RDS_DEFAULT_POSTGRES_IMAGE`` on every start, while reusing the
instance's named volume. A postgres *major*-version bump in ``hmd-postgres-base``
therefore leaves the old data directory behind, and the new binary refuses it:

.. code-block:: text

    FATAL:  database files are incompatible with server
    DETAIL: The data directory was initialized by PostgreSQL version 14,
            which is not compatible with this version 16.3.

Nothing reports that at the point of the change — Floci still calls the instance
``available``, because it has recorded it — so the first symptom would be
whatever connects next failing, a layer removed from the cause.

``up`` therefore checks before Floci starts, comparing the image's ``PG_MAJOR``
against the ``PG_VERSION`` file postgres writes into its own data directory. Both
are readable without starting anything, so the check costs nothing and runs early
enough that no container has crash-looped yet. On a mismatch it names the
volumes, and offers the two ways out:

.. code-block:: bash

    hmd neuronsphere db upgrade --check   # report what would be migrated
    hmd neuronsphere db upgrade           # dump, re-initialise, restore
    hmd neuronsphere down --purge         # or discard the data

``db upgrade`` works in place, because Floci looks for the volume by the name it
derived when it spawned the container; a differently-named copy would simply be
ignored. It dumps with a stock ``postgres:<old>-alpine`` (the configured image
cannot read that data directory — that is the whole problem), clears the volume
so the new image runs ``initdb``, and restores. The old data directory is copied
to ``hmd-pgbackup-<volume>-pg<major>`` first and **never deleted** — this
rewrites a database, and a migration that destroys its only copy is not one worth
offering. That backup deliberately sits outside Floci's ``floci-rds-`` namespace,
so it is neither rescanned by the check nor mistaken by Floci for a live volume.

``nsctl`` performs the same check, in ``internal/pgcheck``, before compose starts
Floci. It is the detector alone: it compares the configured image's ``PG_MAJOR``
against each volume's ``PG_VERSION``, refuses, and names both remedies above.
Migrating a volume stays here, in ``hmd neuronsphere db upgrade`` — a dump and
restore belongs in one place, and both front ends address the same ``HMD_HOME``,
so reaching for the Python CLI costs nothing.

The baseline moved with ``hmd-postgres-base`` 0.3.12, which is the first build to
ship PostgreSQL **14**. Every earlier tag — including
``ghcr.io/neuronsphere/hmd-postgres-base:stable``, which every install defaulted
to — shipped 12.9: the Dockerfile's bump to ``postgres:14-alpine`` was committed
and then never built. An ``HMD_HOME`` whose environment database predates 0.3.12
therefore meets exactly the refusal this section describes on its next start.

Upgrading past the single-Floci collapse (breaking)
~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~

Environments used to run their **own** Floci container, with their own state
under ``$HMD_HOME/.cache/environments/<slug>/floci/data``. They are now accounts
inside the single control-plane Floci, and that older state **cannot be
migrated**: Floci keys persisted records by an account prefix whose on-disk
format it does not document, so any conversion would be a guess.

``up`` therefore refuses to start when it finds a non-empty per-environment
``floci/data``, and names the environments involved. Silently ignoring those
directories would be worse than failing — the environment's Lambdas, API
gateways, buckets and secrets would appear to have vanished while ``up``
reported success. Start clean:

.. code-block:: bash

    hmd neuronsphere down --purge

A ``legacy_layout`` environment is exempt: its "own" Floci data dir *is* the
control plane's, which is still exactly where its state belongs.

Limitations
-----------

- All containers share one Docker network. Environments are isolated at the
  account, cluster and deployment-id level, not at L3.
- ``compose_substitute`` plugin containers stay control-plane-scoped and shared,
  because their compose files hardcode ``container_name``.
- Each environment runs a Postgres container (spawned by Floci as an RDS
  instance), JanusGraph and a k3s cluster. The Floci that serves its account is
  shared with every other environment, so a second environment costs noticeably
  less than the first. Use
  ``HMD_LOCAL_NEURONSPHERE_ENABLE_GRAPH=false`` or
  ``HMD_LOCAL_NEURONSPHERE_ENABLE_K3S=false`` to trim one.
- Platform (legacy) mode has no environments; ``--env`` is rejected there.
