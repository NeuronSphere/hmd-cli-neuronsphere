.. NERD044 Cluster Access From The Command Line

NERD044 Cluster Access From The Command Line
============================================

.. req:: One command opens a working kubectl session on a cluster, local or cloud, and always says which of the two it is acting on.
    :id: HMD_CLI_NEURONSPHERE_NERD044
    :status: proposed

    A person who needs ``kubectl`` on a cluster runs one ``nsctl`` command. For a
    local environment it opens a session on that environment's cluster. For a
    cloud environment it starts the cluster's access bastion, opens the port
    forward, and opens a session, using the person's own temporary credentials,
    so that nobody has to find an instance in the console or know its identifier.
    Either way, the first thing the command prints is which kind of target it is
    acting on, and a command that changes anything in the cloud never chooses
    its target silently.

    Acceptance: against a non-production cluster, one command prints the cloud banner and opens a
    read-only session that cannot change anything; with ``--break-glass`` and a reason it opens
    one that can; afterwards no tunnel and no running bastion remain. With ``--local`` it opens a
    session on a local environment's cluster with the local banner and needs no AWS credentials.
    With no target, or when no bastion carries the tags, it refuses and says what it looked for.

Background
----------

``nsctl`` was built to run the local platform. Its cloud reach so far is
profiles in ``$HMD_HOME/.config/nsctl.toml``, one per tenant, which name an
identity provider and the tenant's services so that ``nsctl login``, the
artifact commands and ``nsctl bom`` can read them. ``NERD012`` states that
every such operation is a **read** of a cloud service and writes nothing.

Reaching a cluster in the cloud is different in two ways. It acts on AWS, not on
a NeuronSphere service, with an AWS identity (the person's single-sign-on
session) that is not the NeuronSphere token. And it changes something: it starts
an instance and opens a session. Both are legitimate for a command line that is
used against cloud environments as well as local ones, but they are new, so this
NERD says where the line is rather than letting it move by accident.

The design it serves is ``hmd-inf-eks-cluster`` NERD001 (a private endpoint,
two human access roles, an on-demand bastion, a Session Manager port forward)
and ``hmd-cli-account`` NERD001 (the single-sign-on groups and permission sets).
This NERD is the client side of both.

.. spec:: A target is one of two kinds, and the command says which first
    :id: HMD_CLI_NEURONSPHERE_NERD044_SPEC001
    :links: HMD_CLI_NEURONSPHERE_NERD044
    :status: proposed

    The command takes either a local target (``--local``, naming a local
    environment, ``local`` when none is named) or a cloud target (``--profile``
    and ``--env``). Its first output line states the kind and the target in
    plain words, for example ``LOCAL  environment tx, cluster on this machine``
    or ``CLOUD  acme / dev, AWS account ..., break-glass, expires 14:32``, and
    the same line stays in the session's prompt banner. A cloud target needs
    ``--profile`` named on the command line or in ``NSCTL_PROFILE``;
    ``default_profile`` in the file never selects a cloud target for this
    command, because the cost of a wrong guess is acting on the wrong account.
    With neither a local nor a cloud target given, the command refuses and
    lists both choices.

.. spec:: The profile names the tenant; the environment's facts are derived
    :id: HMD_CLI_NEURONSPHERE_NERD044_SPEC002
    :links: HMD_CLI_NEURONSPHERE_NERD044
    :status: proposed

    A cloud target is a profile (the tenant, as ``nsctl login`` already uses it)
    plus an environment name. The account, region, cluster name and bastion are
    read from the tenant's deployment service, not typed into ``nsctl.toml``, so
    each fact has one owner. The profile gains one optional key, ``aws_profile``:
    the name of the person's own AWS configuration profile to use. ``nsctl``
    stores no AWS credential and no account identifier in its file. If the
    deployment service does not yet carry an environment's account identifier,
    it gains it; the command does not fall back to a value typed into the file.

.. spec:: Two identities, kept apart
    :id: HMD_CLI_NEURONSPHERE_NERD044_SPEC003
    :links: HMD_CLI_NEURONSPHERE_NERD044
    :status: proposed

    The NeuronSphere token from ``nsctl login`` is used only to ask the
    deployment service where an environment is. The AWS single-sign-on session is
    used only to act. The command never prints, copies or stores either, and it
    reports which identity each step used when a step fails. A missing or
    expired single-sign-on session is reported with the command that renews it.

.. spec:: A cloud session, step by step
    :id: HMD_CLI_NEURONSPHERE_NERD044_SPEC004
    :links: HMD_CLI_NEURONSPHERE_NERD044
    :status: proposed

    For a cloud target the command: finds the bastion by the tags that
    ``hmd-inf-eks-cluster`` NERD001 SPEC005 defines; starts it if it is stopped
    and waits until Systems Manager reports it online; opens a Session Manager
    port forward to the cluster's private endpoint on a free local port, passing
    the reason; writes a kubeconfig to a temporary location without touching
    ``~/.kube/config``; and opens a subshell (or the tool the person names) with
    ``KUBECONFIG`` set. When the subshell exits it closes the tunnel and stops the
    bastion unless told to keep it. If the credentials will expire during the
    session, it says when, before they do, and ends the session at expiry.

.. spec:: Break-glass is deliberate; read-only is the easy path
    :id: HMD_CLI_NEURONSPHERE_NERD044_SPEC005
    :links: HMD_CLI_NEURONSPHERE_NERD044
    :status: proposed

    The command uses the read-only role by default and the break-glass role only
    with ``--break-glass``, which also requires ``--reason``. The reason is passed
    to the port forward so that it appears in the session's recorded event. The
    command does not add anyone to the break-glass group: membership stays in the
    identity provider (``hmd-cli-account`` NERD001 SPEC003).

.. spec:: A local session
    :id: HMD_CLI_NEURONSPHERE_NERD044_SPEC006
    :links: HMD_CLI_NEURONSPHERE_NERD044
    :status: proposed

    For a local target the command needs no AWS identity, no reason and no
    bastion. It opens the same subshell on the named local environment's cluster
    with ``KUBECONFIG`` set, so the experience is the same and only the banner
    differs. If the environment is not running, it says so and names
    ``nsctl env start``; it does not start it.

.. spec:: Where the line is drawn against NERD012
    :id: HMD_CLI_NEURONSPHERE_NERD044_SPEC007
    :links: HMD_CLI_NEURONSPHERE_NERD044
    :status: proposed

    ``NERD012`` says every cloud operation here is a read. That sentence is
    scoped to the commands it specifies. This command is the first that changes
    cloud state, and it does so only as an optional plugin (``NERD018``), never
    in core: it starts and stops the access bastion and opens a session, and
    changes nothing else. It creates no resource, edits no policy and adds no one
    to a group. ``NERD012`` is amended to say so, and any later plugin that acts
    on a cloud account states its own boundary the same way.

.. spec:: Fail loudly, never fall back
    :id: HMD_CLI_NEURONSPHERE_NERD044_SPEC008
    :links: HMD_CLI_NEURONSPHERE_NERD044
    :status: proposed

    If no bastion carries the tags, the command names the tags it looked for and
    the account and region it looked in. It never falls back to a public
    endpoint, another account or another environment, and never infers a target.
    If the single-sign-on role is not assigned to the person, it names the
    permission set to request.

.. spec:: Tested without a cloud account
    :id: HMD_CLI_NEURONSPHERE_NERD044_SPEC009
    :links: HMD_CLI_NEURONSPHERE_NERD044
    :status: proposed

    Unit tests with fake EC2, Systems Manager and deployment-service clients
    cover each step of SPEC004, the refusal cases of SPEC001 and SPEC008, and the
    local path of SPEC006. An acceptance run against a non-production cluster
    shows the banner, a read-only session that cannot write, a break-glass
    session that can, and that the tunnel and bastion are gone afterwards.

Dependencies and open points
----------------------------

* The person's machine needs ``kubectl`` and AWS's ``session-manager-plugin``;
  the command checks for both and says how to install what is missing.
* How the plugin reads the profile. A plugin receives ``HMD_HOME`` and the path
  to ``nsctl.toml`` in its environment (``NERD018``) and could parse the file
  itself, which duplicates the profile schema in a second program. Passing the
  resolved profile in the environment from ``nsctl`` keeps one owner. Undecided.
* Whether the deployment service's environment record already carries the
  account identifier. Not confirmed.
* How long the bastion takes to become reachable once started, and whether that
  argues for keeping it running during working hours. Not measured.
* The plugin's own repository does not exist yet; its NERD follows this one.
