---
docsite: false
---

# Shared and private configuration for actors

Proposal for [upstream issue 3876](https://github.com/agent-substrate/substrate/issues/3876),
checked against `698e868b5` on 2026-12-15.

## Design principles

An `ActorTemplate` specifies the file paths. For each path, the backend
can supply the contents directly or specify a version of a shared
configuration. Substrate makes the files available on a read-only volume
before the application starts.

- PostgreSQL retains configuration versions. Store only non-sensitive data.
- If a worker assignment needs a retry, use the same versions and
  check access again before sending the files.
- When a process resumes from memory, its cached settings may differ
  from the files on disk. The template specifies how to handle this case.
- A reload request tells the application that the files have changed.
  The application validates them and decides when to switch.

## Implementation plan

The first two changes cover startup. The remaining three describe the
proposed behavior for changing inputs and sharing them across atespaces.

| Part | Scope | Implementation |
| --- | --- | --- |
| 1 | Configuration history | Each update creates a version in PostgreSQL. Read the latest version by name, or specify the name, original UID and version number to read an earlier one. |
| 2 | Files at startup | `CreateActor` saves the actor and its settings together. Before requesting a worker, the API server reads the values supplied in the request and the specified versions of configurations in the same atespace. |
| 3 | Snapshot restore and replay | Record which files were present when the actor was suspended. Compare their contents on restore and let the caller reuse the original versions. |
| 4 | Live updates | When a configuration changes, update the files for running actors that subscribe to changes. Report the result of each container's reload request. |
| 5 | Sharing across atespaces | The owner grants access to a specific atespace UID. Check access when the actor first references a configuration and each time the platform supplies the files. |

Part 2 builds on part 1. For example, each actor in an evaluation run
can read version 3 of the rubric and a different submission before
accepting its first request. Publishing version 4 does not change the
grading rules for those actors.

Part 2 leaves worker selection and capacity accounting unchanged.
Templates with `actorConfig` must disable golden snapshots. The API
rejects tag creation when the current template declares `actorConfig`.
A binding can change only while the actor is suspended and has no
retained memory snapshot.

## Architecture

```mermaid
flowchart TB
    client["Platform backend"] -->|"Actor settings"| api
    api["ate-api-server<br/>Check access and read versions"] <-->|"Read and commit"| db[("PostgreSQL<br/>Revisions and snapshot inputs")]
    api -->|"Run, Restore or RefreshConfiguration"| nodeAgent["atelet<br/>Write the files"]
    nodeAgent -->|"Write manifest last"| files["SystemInfo volume<br/>Read-only files"]
    nodeAgent -->|"Start, restore or notify"| worker["ateworker<br/>gVisor or microVM"]
    files -->|"File contents"| app["Sandbox application<br/>Read and apply settings"]
    worker -->|"Run or restore"| app
    worker -.->|"Reload POST"| app
    classDef changed fill:#e7f0ff,stroke:#3465a4,color:#132b4c
    classDef existing fill:#f5f7fa,stroke:#7f8ea2,color:#22344a
    class api,db,nodeAgent,worker changed
    class client,app,files existing
```

Blue marks the proposed changes across all five parts. The dotted arrow
shows an optional reload notification. The first two parts use the existing
SystemInfo mount and need no new worker RPC. Application traffic still
goes through `atenet-router`.

## Workload integration

A team publishes version 3 of a tool catalog with one tool, `inspect`.
Version 4 adds `format`. Access to the tools is managed separately.

| Workload | Configuration | What happens when version 4 is published |
| --- | --- | --- |
| Development workspace | Latest version, `OnResume`, `Restart` | The current process keeps using version 3. On the next resume, a new process reads version 4 and reopens the saved project. Unsaved in-memory state is lost. |
| Agent evaluation | Version 3, `OnResume`, `RequireMatch` | Every case in the run still uses version 3, even if it starts after version 4 is published. The coordinator supplies a different task for each case. |
| Interactive agent | Latest version, `Live`, `Reconcile` | Substrate writes version 4 and notifies the application. The application can finish the current tool call before switching to version 4. |

A coding platform can supply the tool list in `mcp.json`. A CLI that
reads this file only at startup must restart to pick up changes.
Substrate treats the file contents as UTF-8 text.

## API

The [existing SystemInfo API](../../api/ateapi/v1/ateapi.proto) projects
identity and trust bundles. Add an `actorConfig` source in one dedicated
volume. The example below shows the proposed API for an interactive
agent, including live updates and sharing across atespaces. Part 2
supports only same-atespace references with an explicit version.

```yaml
configuration:
  memoryChange: Reconcile
volumes:
- name: settings
  systemInfo:
    dataSources:
    - actorConfig:
        items:
        - {key: tools, path: tools.json, goldenValue: '{"tools":[]}'}
        - {key: project, path: project.json, goldenValue: '{}'}
containers:
- name: agent
  volumeMounts:
  - {name: settings, mountPath: /run/ate/config}
  configuration:
    reload:
      httpPost: {path: /internal/reload, port: 8081, timeoutSeconds: 5}
```

The publisher creates a named `Configuration` in `engineering` and grants
`workspaces` permission to use it. The backend supplies both inputs in
`CreateActor`. PostgreSQL saves the actor and binding in one transaction.

```yaml
metadata: {atespace: engineering, name: project-tools}
data:
  catalog: '{"tools":["inspect"]}'
```

```yaml
actor:
  metadata: {atespace: workspaces, name: session-c}
  actorTemplate: {atespace: workspaces, name: interactive-agent}
initialConfiguration:
  refresh: Live
  items:
  - key: tools
    reference:
      configuration: {atespace: engineering, name: project-tools}
      configurationUid: <configuration-uid>
      key: catalog
  - key: project
    inline: '{"project":"parser"}'
```

- Each key in the template requires either an `inline` string or a
  `reference`. An empty string creates an empty file. Substrate does
  not merge JSON documents.
- Part 2 requires a positive `reference.version` for each reference.
  Two files can use different versions of the same configuration.
  For example, an evaluation can compare the rules from versions 3
  and 4 side by side. The proposal for part 3 allows callers to omit
  the version to use the latest one.
- The proposed default, `OnResume`, updates files on a new worker
  assignment. Calling `ResumeActor` on an already running actor leaves
  its files unchanged. `Live` also updates running actors. Both `Live`
  and `Reconcile` require a reload endpoint on every container that
  mounts the volume.
- A template can declare 1–16 files. Keys are 1–64 bytes. Each
  [relative path](../../internal/volumepath/volumepath.go) is 1–255 bytes
  with at most 16 segments. Part 2 limits each segment to 250 bytes.
  Only the final file name needs five extra bytes for atelet's temporary
  file (`.name.tmp`). Paths must be distinct. A file cannot be another
  file's parent directory. Manifest and temporary names are reserved.
- The 16 KiB limit applies separately to each named configuration,
  the values supplied directly, the golden snapshot defaults and the
  complete set of files. Count the same value twice if it appears in
  two files. Check the limit when accepting and delivering the settings.

### Public operations

`Configuration` has five standard methods for create, get, list, update
and delete. The four [custom methods](../api-style-guide.md#4-custom-methods)
keep input changes separate from full Actor updates and give sharing its
own permission and version.

| Method | Behavior |
| --- | --- |
| `ConfigureActor` | Set or clear the binding. Part 3 adds the option to reuse a snapshot's settings. Supply the actor UID and, for replacement or removal, the current binding UID and version. |
| `InspectActorConfiguration` | Read inline values and references, along with the actor UID, binding UID and binding version needed for edits. Part 4 adds delivery and notification results. |
| `SetConfigurationSharing` | Replace all grants. Supply the configuration UID and, after the first write, the sharing UID and version. An empty list revokes sharing. |
| `QueryConfigurationHistory` | Supply the name and original UID to list versions. Include a version number to read its contents. |

## Storage and authorization

A configuration cannot be deleted while a binding references it. Keep
values out of the actor row, worker events, logs and error messages.

Keep only the current binding for each actor. Replacing it updates one
row, keeps its UID and increments its version. Clearing it removes the row
and its references. A new binding starts at version 1 with a new UID.
Neither operation removes a version of a named configuration.

The proposed layout for parts 3–5 extends these tables with
[additive migrations](../dev/postgresql-schema-evolution.md).

| Record | Contract |
| --- | --- |
| `configuration_heads` | Current version of each named configuration. Track changes to sharing permissions with a separate version number. |
| `configuration_revisions` | Retain every version of each named configuration, including after name reuse. |
| `actor_configuration_bindings` | One current binding per actor, including inline values and configuration references. |
| `configuration_references` | Track which configurations each actor uses. During an update, retain references to both the current and pending configurations. |
| `configuration_delivery` | Keep the last set of files delivered to each actor and at most one pending update. Replace the previous delivery result on each attempt. |
| `configuration_snapshots` | Save the inline values, exact configuration references and file digest needed for replay until the actor discards the snapshot. |
| `configuration_events` | Write changes transactionally and remove them after processing. |

Each publisher controls access to its own configurations. To use a
specific version from another atespace, the consumer needs permission
for that version. Permission to use the latest version does not grant
access to arbitrary earlier versions. Check the grant and the consumer
atespace UID before accepting a reference and again before each delivery.
Values supplied directly in the binding remain within the
[atespace boundary](../guides/authorization.md#known-limitations).

Revoking access lets current work continue. Notify the administrator
and block the next delivery until the grant is restored or the binding
changes. Retiring a configuration prevents new bindings. Removing a
binding stops updates and blocks the next start until a replacement is
available. If a requested version is missing or access is denied, return
an error and leave the binding unchanged.

## Startup and restore

[ResumeActor](../../cmd/ateapi/internal/controlapi/workflow_resume.go)
returns immediately for a running actor. Otherwise, the API server reads
the binding while holding the actor lease. In part 2, every reference
names a specific version, so the server can prepare the files before
requesting a worker. Missing settings fail the request before it reserves
capacity. When the preview is enabled, the API server also checks whether
a replacement template has removed the mount required by an existing
binding.

Part 3 would let an actor use the latest version. Suppose the API server
chooses version 3, assigns a worker and loses the reply. If the publisher
releases version 4 before the retry, the same assignment still needs
version 3. A new assignment can use version 4.

1. Read the referenced versions from one database snapshot. Record them
   with the assignment UID so retries can retrieve them.
2. Check access again before sending the files. Return `PERMISSION_DENIED`
   for a denied reference and `FAILED_PRECONDITION` for missing settings
   or incompatible memory. Close the transaction before making network
   calls.
3. Send the files in [Run or Restore](../../internal/proto/ateletpb/atelet.proto).
   [atelet](../../cmd/atelet/main.go) writes every file before it calls
   the worker. The runtimes use the existing [OCI bind](../../internal/ocispec/ocispec.go)
   and [microVM share](../../cmd/ateworker-microvm/systeminfo.go).
4. Ignore results from earlier assignments, attempts or activations.
   Check for updates again once the actor reaches RUNNING so an edit
   made during restore reaches a running actor using `Live`.

### Memory compatibility

Part 3 requires the template author to set `configuration.memoryChange`.
Substrate first applies the existing template and runtime compatibility
rules. Cold starts, ROOTFS and VOLUMES start a fresh process with the
destination files.

For a MEMORY restore, compare the template UID, file paths and content
digest with the snapshot. Treat unknown settings and snapshots copied
from another actor as mismatches. Matching settings require no reload.

| Policy | When the requested files differ from the snapshot |
| --- | --- |
| `RequireMatch` | Reject the restore before reserving worker capacity. Keep the snapshot for another attempt. |
| `Restart` | Restore the root filesystem and start a new process. Unsaved memory is lost. This requires a usable ROOTFS snapshot. |
| `Reconcile` | Restore the process and notify the application. The application reloads any cached settings and signals when it can serve requests. |

The [golden reconciler](../../cmd/ateapi/internal/controlapi/template_reconciler.go)
uses neutral `goldenValue` inputs exclusively for warm-up. Require them
when golden initialization is enabled and reject them otherwise. Reject
RequireMatch with golden MEMORY or a cross-actor MEMORY tag. Evaluators
can disable golden initialization. A tag can still carry data copied into
memory or durable files.

[RevertActor](../../cmd/ateapi/internal/controlapi/workflow_revert.go) leaves
the binding unchanged. To reuse the settings from a retained snapshot
of the same actor, call `ConfigureActor` with the snapshot ID. The API
server copies the values supplied directly and requests the exact
versions recorded in the snapshot. It checks all permissions before
replacing the binding in one transaction. Publishing a previous value
creates a new version.

## Reload responsibilities

| Component | Responsibility |
| --- | --- |
| API server | Check permissions and choose the requested versions. Record the projected generation separately from each notification result. |
| atelet | Publish the complete read-only file set on the node. Repair failed writes. Never edit the application's writable configuration. |
| ateworker | Use the target actor's [sandbox dialer](../../internal/ateworker/actornet/sandbox.go) to POST to each declared port and path. Send the generation and operation identity, never file contents. Record the HTTP result. |
| Application | Read and validate the files. If needed, replace its own writable copy outside the mount. Decide when to use the new settings and when to accept requests. |

Send a reload request after writing a `Live` update. During a `Reconcile`
restore with changed files, notify the application after networking is
available and before the
[existing wakeup checks](../../internal/wakeupprobe/wakeupprobe.go).
Use the actor's [private address](../../internal/ateworker/actornet/net.go).
Require distinct endpoints and a positive timeout. Use the earlier of
the operation and handler deadlines. Record a 2xx response as accepted,
any other HTTP response as failed and a timeout or lost reply as unknown.
Expose the projected generation and per-container notification outcomes
in `InspectActorConfiguration`. They do not establish which settings
the application has loaded.

A handler must tolerate duplicate calls and ignore stale generations.
If one container fails, record its error and keep the files. Do not
roll back other consumers, block the next revision or prevent suspend.
During restore, an application that needs the new settings before serving
traffic must wait to pass its wakeup probe until it has loaded them.
The application controls when background tasks switch versions.

### Live delivery and suspend

- Record changes to settings, bindings and grants in the transaction
  that saves the edit. Check affected actors in pages. Retry transient
  failures separately for each actor. Updating a configuration never
  wakes a suspended actor or changes a reference to a specific version.
- Under the [actor lease](../../cmd/ateapi/internal/controlapi/workflow_suspend.go),
  check that the actor is running, uses `Live` and still has access.
  Read all versions in one transaction and record the pending update.
  Under the node's actor lock, reject stale attempts and generations.
  After a restart, verify the current assignment first.
- Preserve inodes during live writes.
  Replacing an open file can prevent gVisor from checkpointing.
  Publish `.ate-config.json` last with generation, lengths and
  SHA-256 digests. Report projection only after verification. Readers
  needing a consistent set must check every file against the manifest
  and reread the manifest before switching. Retry incomplete reads and
  stale cached generations.
- If a write fails, skip the notification and recheck access before retrying. A
  lost node reply requires manifest verification. A lost application
  reply does not. Ignore superseded results. Moving to OnResume or
  deleting a binding cancels unstarted refreshes.
- Before entering `SUSPENDING`, verify the files or return `UNAVAILABLE`.
  Record the inputs with the pending checkpoint. Reuse them on retry and
  confirm them when the worker captures the snapshot. Uploading it later
  must not change those inputs. Suspend never calls the application or
  changes the existing network shutdown sequence.

## Verification

The prototype ran on a single-node kind cluster. Cross-node restore and
rolling upgrades still need testing. The cases below cover all five parts.

### API and storage tests

- Check empty files, exact size limits, duplicate keys, invalid paths,
  oversized inputs and disabled features. Require a memory policy in
  part 3 and reload handlers for `Live` and `Reconcile` in part 4.
- Run the [partitioned store tests](../../cmd/ateapi/internal/store/atepg/partition_test.go).
  Replacing a binding leaves one row. Clearing it leaves none. Both
  operations preserve named configuration versions.
- Use [BlockReply](../../cmd/ateapi/internal/functionaltest/harness/grpcfake/fault.go)
  to retry an assignment after a publisher updates a configuration.
  The retry must use the original versions. A new assignment can use
  later ones. A failed binding must leave no worker reservation.
- Resolve all requests for the latest versions from one database snapshot.
  Check that a delayed result cannot change a newer assignment and
  that requests to running actors skip configuration reads.

### End-to-end tests

Use the [Go harness](../../internal/e2e/README.md),
[identity fixture](../../internal/e2e/suites/identity/identity_test.go)
and [probe](../../internal/e2e/fixtures/probe/main.go) on gVisor and microVM.
Compare the API response with fresh file reads and application behavior.
Use markers in memory, on the root filesystem and in a durable directory
to distinguish a cold start from each kind of restore.

| ID | Scenario | Expected result |
| --- | --- | --- |
| E01 | Start two actors from one golden snapshot and clone a tag. | Each actor reads its own files, including through open file descriptors. The mount is read-only. A missing binding blocks startup. |
| E02 | Publish a new rubric between submissions that request the same version. Then change one inline value after suspend. | Both graders read the original rules at startup without an HTTP server. `RequireMatch` rejects the changed input and preserves the snapshot. |
| E03 | Resume a workspace with `Restart` after its configuration changes. | A new process reads the new files, updates its writable copy and retains the project and root filesystem. |
| E04 | Publish a tool during a request to a `Live` actor and an `OnResume` actor. | The first actor can switch tools on its next request. The second keeps the old tools until it resumes. |
| E05 | Delay the wakeup probe until the application loads its settings. Repeat with a failed reload and a passing probe. | The probe controls incoming traffic. A failed notification alone does not block restore. Check background work separately. |
| E06 | Combine two publishers with inline settings. Deny one grant, grant access, then revoke it while the actor runs. | Check both publishers. A revoked grant triggers an alert and blocks the next delivery while current work continues. |
| E07 | Interrupt file writes, fail one of two handlers, lose a reply and race an update with suspend. | Reject incomplete files. A failed handler does not block the next update or suspend. Suspend retries use the same files without calling the application. |
| E08 | Revert an actor, restore a snapshot's inputs, test `VOLUMES` recovery and clear the binding. | Revert preserves the binding. Replay restores the original inputs. Clearing the binding or expiring the snapshot leaves named versions readable. |
| E09 | [Resume on another node](../../internal/e2e/suites/demo/multinode_test.go) after synchronous and asynchronous suspend. | Verify the node changed, the process retained its memory and the destination has the expected files. |
| E10 | Run the [upgrade suite](../../internal/e2e/upgrade/upgrade_test.go) with the [preview gate](../dev/preview-gates.md) off, on and off again. | Old binaries can use the new schema. Workers receive only fields they understand. Cleanup still works after disabling the preview. |

Run E01–E08 in PR jobs with the preview enabled. E09 needs two eligible
nodes and E10 needs a separate upgrade job. A skipped test does not count
as a pass. Follow the [version skew rules](../reference/version-skew-policy.md#api-fields).
Workers must understand new fields one minor release before atelet sends
them. Enabling a preview forfeits rollback guarantees.
