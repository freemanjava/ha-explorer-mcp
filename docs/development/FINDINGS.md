# Findings

One inbox for everything that arrives mid-work and does not belong to the task in
hand: bugs, wrong assumptions, documents that disagree, scope wider than its box —
and your own ideas. One inbox, not two: a second list is the one that gets
forgotten.

**Log here instead of fixing opportunistically.** A finding fixed inside an
unrelated task produces a diff nobody can review and status nobody can trust.

**This file is a pipeline, not a graveyard.** Three things keep it moving:
`NEXT.md` shows open counts by state, so every session sees them; `queue-next`
items are drained at every `plan`, and always before the queue runs dry; and a
finding closes only when the tasks it became close — not when they are queued.

Triage states:

| state | meaning | next step |
|---|---|---|
| `blocks-active` | the current task cannot honestly close | stop, take it to the owner |
| `queue-next` | real work, not urgent enough to interrupt | turn into tasks via `devflow plan` |
| `defer` | real, but not now | stays here, revisited at planning |
| `wont-fix` | accepted as-is | record why, so it is not re-litigated |
| `resolved` | the work it became has landed | nothing — it leaves the open counts |

`resolved` is the only state `NEXT.md`'s open-findings block does not count. Move
a finding here when the tasks it became have closed, and fill its **Outcome**;
never before, or the pipeline quietly loses it.

An `unknown` is the one kind whose **impact cannot be assessed until it is
verified** — an unchecked assumption the work already rests on. It is resolved by
`devflow verify`, not by planning around it, and its impact line says so rather
than carrying a guess. Verification either establishes the fact, or voids the
question — in which case the tasks built on it are re-planned, not patched.

Closed findings stay, with their outcome — the reasoning is worth more than the
tidiness.

**The triage line is a grep contract.** `NEXT.md`'s open-findings counts are
derived by matching it, so write it exactly as
``**Triage:** `<state>` `` — at column 0, state backticked, nothing else on the
line. A finding whose triage line is phrased freely is a finding no session will
count, and an uncounted `queue-next` is exactly the captured work this file exists
to stop losing. Same contract as the checkboxes: `^- [x]` at column 0.

---

### F-1 · Exact read-only WebSocket registry commands are unverified · 2026-08-23

**Kind:** `unknown`

**What:** Q1 of `docs/HA_Inspector_MCP_Research_and_Architecture.md` §22. The doc
§11.1 lists `config/entity_registry/list`, `config/entity_registry/get`,
`config/device_registry/list`, `config_entries/get`, `repairs/list_issues` as an
illustrative allow-list, and §26 says explicitly that this is a design baseline,
not a guarantee that every listed command is stable. Nobody has run these against
the target HA release. Areas, floors and labels have no commands listed at all.

**Impact:** Unknown pending verification. It is the input to the Phase 01 gateway
allow-list, which is the project's primary security boundary — an allow-list
written from an unverified list is either too narrow (tools silently fail) or too
wide (a command nobody checked the semantics of).

**Triage:** `resolved`

**Outcome:** Closed 2026-08-23 by `P0-04`. All twelve candidate commands —
including the areas, floors and labels the doc listed none for — were run
against live HA `2026.8.3` and all exist. Evidence, with response schemas and
per-command admin requirements, in
[`../research/2026-08-23-ha-registry-apis.md`](../research/2026-08-23-ha-registry-apis.md).
Phase 01's allow-list is now derivable from observation rather than from §11.1's
illustrative list.

### F-2 · Config-entry read API behavior and admin requirement unverified · 2026-08-23

**Kind:** `unknown`

**What:** Q2 of the architecture doc §22. §6 marks config entries as REST
"partial", WebSocket "✓". Some HA config-entry WebSocket commands historically
require an admin-authenticated connection. Whether an App using
`SUPERVISOR_TOKEN` through the Core proxy satisfies that is unverified.

**Impact:** Unknown pending verification. If admin is required and unavailable,
`list_integrations` and `get_integration` (`P3-03`) must be re-scoped or dropped,
which changes the Phase 03 catalog and the `get_system_overview` counts.

**Triage:** `resolved`

**Outcome:** **Partially** closed by `P0-04`, deliberately not fully. What is now
observed: of the config-entry commands, only `config_entries/get_single` requires
admin — `config_entries/get` returns all entries with the full field set to a
non-admin user, so `list_integrations` / `get_integration` (`P3-03`) can be built
on the list and need not be re-scoped.

What remains open is this finding's actual question: both `P0-04` runs used a
*user's* long-lived token, so whether the App's `SUPERVISOR_TOKEN` principal
through the Core proxy counts as admin is still unverified. That residue belongs
to **F-4** / `P0-06` and must not be assumed settled by the evidence above.

**Closed 2026-08-23 by `P0-06`.** That residue is answered: Supervisor's Core
proxy forwards every App request with Home Assistant's own Supervisor token, and
Core 2026.8.3 creates that user in `GROUP_ID_ADMIN`
(`docs/research/2026-08-23-supervisor-permissions.md`, result 1). The App's Core
principal *is* admin, so `config_entries/get_single` is reachable and nothing in
`P3-03` needs re-scoping.

### F-3 · Automation config and trace retrieval may be unreachable from an App · 2026-08-23

**Kind:** `unknown`

**What:** Q3 of the architecture doc §22. §6 marks automation config and traces
as "internal/special" and "adapter/verify", with traces possibly living in
`.storage` — which v1 has decided not to mount (ADR-004). Two of the twenty v1
tools (`get_automation`, `get_automation_traces`) and the entire §13.1
investigation workflow rest on this.

**Impact:** Unknown pending verification. If traces are unreachable read-only, it
is not a small degradation: the flagship "why did this automation sometimes not
run?" workflow needs a different evidence source (logbook, `last_triggered`,
dependency history) and `P3-07` plus Phase 05 are re-planned.

**Triage:** `resolved`

**Outcome:** **Resolved** by `P0-05` —
`docs/research/2026-08-23-ha-automation-traces.md`. Automation config and full
traces *are* reachable read-only over the normal WebSocket API on 2026.8.3; no
`.storage` mount is needed and ADR-004 stands. They are, however, **admin-gated
without exception**, so whether the two tools exist for an App is now decided by
F-4 / `P0-06`. The fallback path, if not: `last_triggered` +
`logbook/get_events` + `context_id` correlation, both observed working for a
non-admin principal. Consequences filed as F-11 (degraded mode) and F-12
(trace privacy).

**Closed 2026-08-23 by `P0-06`.** The open dependency resolves in the tools'
favour: the App's Core principal is admin (see F-2's closing note), so
`get_automation` and `get_automation_traces` exist in v1. F-11's degraded branch
stays required for non-Supervisor deployments — it is now the exception, not the
expected path.

### F-4 · Supervisor endpoints available under minimal permissions unverified · 2026-08-23

**Kind:** `unknown`

**What:** Q4 of the architecture doc §22. §15.2 sets `hassio_api: false` as the
desired baseline, while §6 marks Core CPU/RAM, OS/Supervisor info and App state
as "v1 if permitted". These two statements have not been reconciled against a
running Supervisor.

**Impact:** Unknown pending verification. Determines whether `get_system_health`
and `list_apps` exist in v1 at all, and whether the App manifest must request a
permission the security posture currently forbids — a trade the owner decides,
not the implementation.

**Triage:** `resolved`

**Outcome:** **Resolved** by `P0-06` —
`docs/research/2026-08-23-supervisor-permissions.md` maps every endpoint the two
tools need to the role that grants it, derived from Supervisor `2026.08.0`'s
security middleware at a pinned tag. The reconciliation §15.2 and §6 lacked:
under `hassio_api: false` an App reaches `/info`, `/addons/self/*` and
`/supervisor/ping` — enough for a *partial* `get_system_health` and not enough
for `list_apps`, which has no enumeration path. One line
(`hassio_api: true`, role left at its `default`) reaches `/supervisor/info`,
whose embedded `addons[]` makes `list_apps` implementable without the `manager`
role the `/addons` collection would need. The trade is written up as a
`needs-decision` entry in phase 00 and deliberately not applied. Two results
outside the question came with it: the App's Core principal is admin (closing
F-2's and F-3's residues) and `hassio_api: false` is not an enforced ceiling
(**F-13**).

### F-5 · Recorder statistics API stability and cost unverified · 2026-08-23

**Kind:** `unknown`

**What:** Q5 of the architecture doc §22. §6 footnote (*) warns that recorder
statistics WebSocket APIs are documented mainly through developer change notices,
not a stable public reference, and §26 warns the query-budget numbers in §10 are
starting defaults, not measured Raspberry Pi limits.

**Impact:** Unknown pending verification. Picking the wrong source makes the
Phase 04 statistics tools either brittle across HA upgrades or slow enough to
strain the recorder on a Pi — and the budget defaults in `P2-01` are guesses
until something is measured.

**Triage:** `resolved`

**Outcome:** **Resolved** by `P0-07` — evidence in
[`docs/research/2026-08-23-ha-history-statistics.md`](../research/2026-08-23-ha-history-statistics.md).
All three recorder statistics commands exist and answer at Core 2026.8.3, and
statistics are 1–3 orders of magnitude cheaper than history for the same window.
Source order: statistics first, WS `history/history_during_period` for raw
states, REST `/api/history/period` as documented fallback. Multi-entity cost
remains unmeasured and is filed as **F-14**.

### F-6 · Zigbee metric normalization across ZHA and Zigbee2MQTT unverified · 2026-08-23

**Kind:** `unknown`

**What:** Q9 of the architecture doc §22. The §13.2 investigation workflow
("Zigbee devices intermittently disappear") assumes LQI/RSSI and parent topology
can be read in a comparable way regardless of which Zigbee integration is in use.

**Impact:** Unknown pending verification. Decides whether Phase 05 needs a
per-integration diagnostic plugin architecture or a flat analyzer — a structural
difference, but one that costs nothing to defer until Phase 04 closes.

**Triage:** `resolved`

**Outcome:** **Closed 2026-09-05 by `P5-01`** —
`docs/research/2026-09-05-zigbee-mesh-metric-normalization.md`, decided as
**D-05-5**. The answer is *flat analyzer plus a hint table*, not a
per-integration plugin seam: both integrations expose link quality and signal
strength as ordinary state-machine entities with recorder history, and disagree
only on the entity name, on whether a `device_class` marker exists, and on
whether the entity is enabled by default — differences a constant and
`MissingEvidence` absorb. The ZHA half is pinned-source evidence, not live: the
owner's installation has zero `zha` devices. One consequence outlives this
finding as **F-27**: `via_device_id` is a coordinator star on both
integrations, so D-05-3's shared-parent cluster annotation is vacuous for
Zigbee.

Previously: **Queued 2026-09-05 as `P5-01`**, at the head of Phase 05's queue. The
trigger the five previous deferrals named — `P4-05` closing Phase 04 — has
fired, and this `plan` wrote the boxes that consume the answer. It goes
*first*, not alongside them: the answer decides whether `P5-04` (clustering)
and `P5-06` (`analyze_integration_health`) need a per-integration seam or stay
flat, and designing those before observing it would be a structural decision
made on an unverified premise. Phase 05's Decisions entry is now
`needs-verify`, ticked in `P5-01`'s own cycle with the flat-vs-plugin record
written. Closes when `P5-01` closes.

Previously: Re-triaged at the third 2026-09-05 `plan` and **left deferred** a
fifth time on narrower but unchanged grounds: Phase 04 is down to one open box
(`P4-05`), so the statistics layer now largely exists — but Phase 05 still has
no boxes to consume the answer, and `P4-05` closing is the single event that
both triggers Phase 05's breakdown and makes this worth verifying. Revisit
there, not before. Re-triaged at the second 2026-09-05 `plan` and **left
deferred** a fourth time on unchanged grounds: Phase 04 still has three open boxes
(`P4-04`, `P4-05`, `P4-06`), so the statistics layer this verification needs
still does not exist and Phase 05 still has no boxes to consume the answer.
Re-triaged at the first 2026-09-05 `plan` and **left deferred** a third
time: Phase 04 still has not closed — this `plan` is the one that queues its
five boxes — so the statistics layer the verification needs does not exist yet.
Re-triaged at the 2026-08-25 `plan` and **left deferred** on
unchanged grounds. Previously re-triaged 2026-08-24 on the same grounds: Phase 04 has not closed and Phase 05
still has no boxes. Originally re-triaged at the 2026-08-23 `plan`. It is
owned by Phase 05's `needs-decision — Zigbee/mesh metric normalization` entry,
Phase 05 has no boxes yet, and verifying it needs a running Zigbee installation
plus the statistics layer Phase 04 has not built. Verifying now would produce
evidence nothing can consume.

### F-7 · Go module path is an assumption, not a fact · 2026-08-23

**Kind:** `inconsistency`

**What:** `go.mod:1` declared `a placeholder module path from an early username`. This
was chosen during scaffolding because the repository had no remote; the owner's
actual repository URL was never stated. The project's own name is also
inconsistent: the directory is `ha-explorer-mcp`, the architecture doc calls the
product "HA Inspector MCP", and the Makefile builds `ha-inspector-mcp`.

**Impact:** Cheap now, annoying later — changing a module path rewrites every
import in the tree. Fixing it before `P0-01` pins dependencies costs one edit.

**Triage:** `resolved`

**Outcome:** Closed 2026-08-23. The owner supplied the repository
(`https://github.com/freemanjava/ha-explorer-mcp.git`), so the module path is now
`github.com/freemanjava/ha-explorer-mcp` — corrected before any internal import
existed, at a cost of one line. Recorded as a decision in
`phases/00-spike-foundations.md`.

The naming inconsistency it also raised is **left standing deliberately**: the
repository and module are `ha-explorer-mcp`, the product and binary are
`ha-inspector-mcp`. That is a normal split (repo name vs product name) and
renaming either now would churn the remote or the architecture doc for nothing.
Revisit only if it starts confusing someone.

### F-8 · Supervisor App builder's build context is unverified · 2026-08-23

**Kind:** `unknown`

**What:** `addon/Dockerfile` (from `P0-02`) compiles the Go binary in its build
stage, so it needs the whole repo — `go.mod`, `cmd/`, `internal/` — as build
context, not just the `addon/` folder. It was verified manually with
`docker buildx build -f addon/Dockerfile .` from the repo root. Whether Home
Assistant Supervisor's own App builder invokes `docker build` with the addon
folder as context (the conventional layout) or the repository root was never
checked against real Supervisor behavior.

**Impact:** Unknown pending verification. If Supervisor builds with
`addon/` as context, the image never builds on a real installation despite
passing this repo's local check — a deploy-time failure the current DoD
(image builds via `docker buildx` from repo root) does not catch.

**Triage:** `resolved`

**Outcome:** Verified by `P0-08`, confirmed true: Supervisor's own builder
(`supervisor/apps/build.py`, `home-assistant/supervisor@main`) mounts only the
App's own folder read-only as build context — not the repo root. `addon/Dockerfile`
does not build under a real Supervisor App build. Evidence:
`docs/research/2026-08-24-supervisor-addon-build-context.md`. The required
layout change is filed separately as **F-16**.

### F-9 · Probe report leaks installation ids through map-shaped object keys · 2026-08-23

**Kind:** `defect`
**What:** `cmd/spike/shape.go` renders every object as "keys are schema". When a
payload uses an object as a *map keyed by id*, those ids are values, not field
names, and reach the report. Observed in the `P0-04` admin run:
`config/device_registry/list` → `config_entries_subentries` emitted 27 literal
config-entry ids (ULIDs and 32-char hex) from the owner's installation.
`cmd/spike/shape_test.go`'s `TestShape_PayloadValues_NeverEmitted` did not catch
it because its fixture has no map-shaped object.
**Impact:** Defeats the one guarantee the probe output rests on — that a report
pasted into a chat and committed to `docs/research/` carries no data from the
installation. Ids are not secrets, but they identify a specific install and the
redactor is either trustworthy or it is not.
**Triage:** `resolved`
**Outcome:** Fixed inside `P0-04` — the defect is in the vehicle that task
built and would have re-leaked on the task's own second (non-admin) run, so it
is in scope rather than unrelated work. The task closed 2026-08-23, so the
finding closes with it; state corrected from `queue-next` at the 2026-08-23
`plan` (it had been left open while its work was already landed).

### F-10 · HA applies no per-user filtering to registry reads · 2026-08-23

**Kind:** `scope`
**What:** `P0-04`'s two runs (admin and `is_admin: false`) returned
**byte-identical** payload sizes for every shared command — entity registry
584 456 B / 952 entities, device registry 51 591 B / 69 devices, config entries
18 115 B / 35 entries. A non-admin sees the entire registry. `get_config`
likewise returns `latitude`, `longitude` and `location_name` to a non-admin.
Evidence: [`docs/research/2026-08-23-ha-registry-apis.md`](../research/2026-08-23-ha-registry-apis.md).
**Impact:** Phase 02's privacy classification cannot lean on Home Assistant
having already filtered by principal — it has not. Every privacy decision this
server makes is the *only* one made. Home coordinates in particular arrive from
`get_config` on a path that has nothing to do with the history tools where the
doc's privacy profiles currently focus.
**Triage:** `resolved`
**Outcome:** Planned 2026-08-23 into **`P2-02`**, which now carries it as a DoD
assertion (installation coordinates classify `PRIVATE` on the classification
table) plus a Phase 02 design note stating that HA filters nothing by principal.
No new box: this sharpens the classification task rather than adding a separate
reviewable change. **Closed 2026-08-25:** `P2-02` classified the coordinates
and `P2-03` applied it — `Redactor.Config` coarsens `latitude` / `longitude` to
one decimal and leaves `location_name` untouched, asserted by test.

### F-11 · Automation tools need a defined degraded mode, not just a happy path · 2026-08-23

**Kind:** `scope`

**What:** `P0-05` established that `automation/config`, `trace/list`,
`trace/get` and `trace/contexts` are all admin-gated on 2026.8.3
(`docs/research/2026-08-23-ha-automation-traces.md`). Whether the App's
`SUPERVISOR_TOKEN` principal clears that bar is F-4 / `P0-06`. Phase 03's
`get_automation` and Phase 05's §13.1 workflow are currently written assuming
the data is there.

**Impact:** Both branches must be built regardless of how `P0-06` lands: an App
that is admin today can be deployed against an installation where it is not.
`get_automation_traces` needs an `unsupported` path carrying the reason, and the
investigation workflow needs a documented degraded mode over `last_triggered` +
`logbook/get_events` + `context_id` correlation. Not planning it now means
discovering it in Phase 05, where it is a rewrite rather than a branch.

**Triage:** `resolved`

**Outcome:** Planned 2026-08-23 into **`P3-07`**, whose DoD now requires both
branches and a *permission*-flavored `unsupported` distinct from the
version-flavored one, with the degraded path exercised by a test rather than
only documented; Phase 05's candidate scope gained the matching §13.1 degraded
workflow bullet. Closes when `P3-07` closes — re-confirmed at the 2026-08-25
`plan`, which queued `P3-07` as row 9; no further box is needed.

**Closed 2026-09-05 by `P3-07`.** `get_automation`/`get_automation_traces`
build both branches: a permission refusal (`automation/config`/`trace/list`
answering `unauthorized`) degrades to `Unsupported` naming the fallback, and
`get_automation_traces` additionally fetches that fallback live —
`last_triggered` from `list_automations`' source and `logbook/get_events`,
correlated by `context_id` — into the response's `fallback_last_triggered`/
`fallback_events` fields, rather than only documenting that the fallback
works. A version-absent command (`unknown_command`) degrades separately,
naming the detected HA version, with no fallback fetch attempted. Exercised
by `internal/ha`'s `TestCoreReader_LogbookEvents_MapsEvents` and
`internal/mcp`'s `TestGetAutomationTraces_PermissionRefused_AttachesFallbackEvidence`/
`TestGetAutomationTraces_VersionAbsent_NoFallbackFetched`. One gap surfaced
during the close: the fallback's logbook events bypass `internal/redact`'s
privacy classification, unlike every other entity-derived field this project
returns — filed as **F-23** rather than folded into this task, since it is
absent from `P3-07`'s DoD and widens this box's scope.

### F-12 · Automation traces embed whole entity states and a user id · 2026-08-23

**Kind:** `inconsistency`

**What:** A `trace/get` response carries, under
`trace["trigger/N"][i].changed_variables`, the automation's own state and the
trigger's `from_state` / `to_state` — each a complete state object including
`attributes.friendly_name`, `attributes.icon` and `context.user_id`
(`docs/research/2026-08-23-ha-automation-traces.md`). The architecture doc treats
traces as diagnostic structure and classifies sensitivity at the entity level.

**Impact:** A trace is as sensitive as the entities it touched, plus it names a
user. Classifying traces as low-sensitivity diagnostic data would route personal
data past the privacy profile that exists to hold it — threat T2's neighbour, and
a straight contradiction of the doc §4 privacy model. `internal/policy` must
classify trace payloads by their embedded entities, and `internal/redact` must
walk into `changed_variables`, not only into top-level attributes.

**Triage:** `resolved`

**Outcome:** Planned 2026-08-23 into **`P2-02`** (payloads classify by the
entities they embed, asserted with a captured trace fixture) and **`P2-03`** (the
redaction walk descends into nested state objects, asserted at
`changed_variables` depth), plus a Phase 02 design note that sensitivity travels
with embedded payloads, not with the endpoint. **Closed 2026-08-25:** both
landed — `ClassifyPayload` walks embedded entities, and `P2-03`'s redaction walk
comes back clean at `changed_variables` depth against a planted-secret trace
fixture.

### F-13 · `hassio_api: false` does not prevent Supervisor access · 2026-08-23

**Kind:** `inconsistency`

**What:** Core registers the WebSocket command `supervisor/api`
(`homeassistant/components/hassio/websocket_api.py` at 2026.8.3,
`WS_TYPE_API = "supervisor/api"`), which accepts a free-form `endpoint` **and a
free-form `method`** and calls Supervisor with Core's own token. It is gated only
on `connection.user.is_admin`, and everything this App sends through the Core
proxy runs as Home Assistant's Supervisor user, which is in `GROUP_ID_ADMIN`
(`docs/research/2026-08-23-supervisor-permissions.md`). Home Assistant blocks the
HTTP-shaped equivalent (`BLACKLIST` in Supervisor's security middleware) but not
this one.

**Impact:** Two things, one design and one documentation. (1) `supervisor/api` is
a universal escape hatch *and* a write path in a single WebSocket command — the
exact shape CLAUDE.md rules 1 and 2 forbid. Phase 01's gateway must deny it by
name, with a test, and the deny must not depend on the App manifest, which does
not stop it. (2) Any statement that `hassio_api: false` *prevents* Supervisor
access is false; the manifest declares intent and bounds a future bug's blast
radius, it is not a wall. The architecture doc §15.2 and the `P0-02` manifest
comment both read as though it were.

**Triage:** `resolved`

**Outcome:** Planned 2026-08-23 into **`P1-07`** (`phases/01-ha-access-gateway.md`),
which adds a named deny set in front of the gateway's allow-list — `supervisor/api`
first — asserted denied independently of both the allow-list and the App
manifest, and corrects the §15.2 and `addon/config.yaml` wording in the same
change. The design record for why a deny-list exists at all beside a fail-closed
allow-list is in that phase's *Decisions*. **Closed 2026-08-24**: `P1-07` landed
the named deny set in `internal/ha/gateway.go`, and architecture doc §15.2 and
`addon/config.yaml` now say `hassio_api: false` is not the enforcement point.

### F-14 · Multi-entity history and statistics cost is unmeasured · 2026-08-23

**Kind:** `unknown`

**What:** `P0-07` measured every history and statistics query against exactly
one entity ([`docs/research/2026-08-23-ha-history-statistics.md`](../research/2026-08-23-ha-history-statistics.md),
*Not established*). The queries that will actually strain a Pi are the ones a
fleet-wide detector issues — `history/history_during_period` or
`recorder/statistics_during_period` over dozens of entity ids at once — and
nothing observed says whether that cost is linear in the number of entities, or
whether one batched call beats N single-entity ones.

**Impact:** Unknown pending verification. It decides the shape of the Phase 04
detection queries (batched vs per-entity) and the Phase 02 budget limits, which
CLAUDE.md requires to be measured against a real recorder rather than guessed.
The source *order* recommended by `P0-07` does not depend on it — statistics win
by 1–3 orders of magnitude per entity — so this blocks tuning, not design.

**Triage:** `resolved`

**Outcome:** Closed 2026-08-24 by **`P0-09`** —
[`docs/research/2026-08-24-ha-multi-entity-query-cost.md`](../research/2026-08-24-ha-multi-entity-query-cost.md).
Neither command is linear in entity count: cost tracks recorded rows, so the
first 50 ids of a mixed 200-id set cost more than the remaining 150. One
batched call beat N single-entity ones at every rung of both commands (1.4×–50×
on time, identical bytes for history), the saving being round trips rather than
payload. Starting values named for `MaxBytes`, `MaxHistoryPoints`, `MaxEntities`
and `Deadline` per budget class, plus an entity-day pre-flight estimate, all
attributed to the measurement — `P2-01` can now cite evidence. Spawned **F-17**
(batched statistics bytes exceed the summed singles, unexplained, `defer`).

### F-15 · F-9's leak recurred: entity-id-keyed maps were not covered · 2026-08-23

**Kind:** `defect`

**What:** F-9 taught `cmd/spike/shape.go` to withhold object keys when they are
ids, but `isIDKey` recognised only a ULID and a 32-char hex digest. HA keys
`history/history_during_period` and `recorder/statistics_during_period` answers
by **entity id**, which matched neither, so the first `P0-07` probe run printed
`sensor.<…>` into `report.md` — the same guarantee F-9 exists to protect,
broken by a different key format four tasks later.

**Impact:** The redaction guarantee is what makes a probe report safe to paste
into a chat and commit to `docs/research/`. A partial one is worse than none,
because it is trusted. The leaked report was local and gitignored; no id reached
the repository, and the research file written from it carries none.

**Triage:** `resolved`

**Outcome:** Fixed inside `P0-07`, the task whose probe re-leaked it: `isIDKey`
now also matches `domain.object_id`, `TestShape_EntityIDKeyedMap_KeysWithheld`
asserts it, and the probe additionally routes every rendered shape through a
`redactor` seeded with the ids it requested — so a future key format that slips
past the pattern is still caught for the ids the probe itself chose.

### F-16 · `addon/Dockerfile` cannot build under Supervisor's real App builder · 2026-08-24

**Kind:** `defect`

**What:** Confirmed by `P0-08`
(`docs/research/2026-08-24-supervisor-addon-build-context.md`): Supervisor's
builder passes only the App's own folder (`addon/`) as Docker build context,
read-only. `addon/Dockerfile:9-11` copies `go.mod`, `go.sum`, `cmd/`,
`internal/` from the repository root, one level above that context — none of
those paths exist inside a real Supervisor build. The build stage fails at the
first `COPY` on any installation that builds the App locally through
Supervisor, even though `docker buildx build -f addon/Dockerfile .` run by hand
from the repo root (the `P0-02` DoD's check) passes.

**Impact:** The App cannot currently be installed as a local build on real
Home Assistant Supervisor — only the hand-run repo-root build works. This is a
deploy-blocking defect, not a style issue: nothing downstream of packaging
(all of Phase 03+) can be run on real hardware until it is fixed.

**Triage:** `resolved`

**Outcome:** Planned 2026-08-24 into **`P0-11`**. Of the three candidate fixes
named in `docs/research/2026-08-24-supervisor-addon-build-context.md`, the owner
chose the third — publish a prebuilt multi-arch image and reference it via
`config.yaml`'s `image:`, deleting the local-build path entirely; rationale and
rejected alternatives are recorded as the **App distribution** decision in
`phases/00-spike-foundations.md`. The private-registry half of that choice
spawned **F-19**, verified first by `P0-10`. **Closed 2026-08-25**: `P0-11` closed, live-verified on the owner's real Home
Assistant OS / Raspberry Pi — the App pulls from GHCR and starts. Three defects
surfaced only under the real Supervisor and are recorded in that task's journal
entry (missing `repository.yaml`, non-executable `COPY`'d binary, AppArmor
granting `mr` where `exec` needs `ix`).

### F-17 · A batched statistics answer is ~30% larger than the same ids fetched singly · 2026-08-24

**Kind:** `unknown`

**What:** Measured by `P0-09`
([`docs/research/2026-08-24-ha-multi-entity-query-cost.md`](../research/2026-08-24-ha-multi-entity-query-cost.md)):
`recorder/statistics_during_period` over 200 statistic ids returns 131 530 B
(24h) and 939 984 B (7d), while the *same* 200 ids fetched one per call sum to
101 793 B and 721 895 B. Point counts are identical in both directions (1 196
and 8 684), so the difference is ~25 B of extra serialization per point, not
extra data, and the ratio is stable across both windows. History shows no such
effect — batched and summed bytes agree within 200 B at every rung.

**Impact:** Unknown pending verification, and small either way: statistics
remain 8× smaller and 26× faster than history at fleet width, so the source
order and the batching recommendation do not depend on it. It costs ~30%
accuracy in the statistics half of `P2-01`'s pre-flight byte estimate. The
estimate uses the larger batched figure, so the error is conservative.

**Triage:** `wont-fix`

**Outcome:** **Closed `wont-fix` at the 2026-10-03 `plan`**, by the standing decision recorded below: Phase 05 closed with no production `Preflight(policy.SourceStatistics, …)` call site, so the ~30% error never bound, and it errs conservative. F-36 (the one idea that would add such a call site) stays deferred; if it is ever built, its `verify` re-measures batched statistics bytes anyway. Re-triaged at the 2026-09-05 Phase 05 `plan` and **left deferred**, trigger
unchanged: no `P5-*` box adds a `Preflight(policy.SourceStatistics, …)` call
site — the composite analyzers compose P4-02/P4-03 over
`history/history_during_period`, the same source `get_entity_statistics` reads.
Standing decision for the next `plan`: if Phase 05 closes with still no such
call site, this becomes `wont-fix` (the ~30% error never bound, and errs
conservative), not another deferral. Open. Re-triaged at the third 2026-09-05 `plan` — the trigger the
last deferral named has now fired, and the answer it asked for is *no*. `P4-04`
closed 2026-09-05, and `get_entity_statistics` reads
`history/history_during_period` and pre-flights against `policy.SourceHistory`
(`internal/mcp/statistics_tools.go`), so `P2-01`'s *statistics* byte estimate
still did not bind. No production call site passes `policy.SourceStatistics` to
`Preflight` at all — the only references are `internal/policy/preflight.go`
itself, `cmd/spike` and tests — which `P4-04`'s own decision record anticipated
("revisit if a statistics-API source is ever added"). **Left deferred**, with
the trigger restated as a condition on the code rather than on a task id: the
first production `Preflight(policy.SourceStatistics, …)` call site. Until one
exists the ~30% error costs nothing, and it errs conservative when it starts to.
F-25 shares that trigger. Re-triaged at the second 2026-09-05 `plan` and **left
deferred** again, with the trigger unchanged and now one task away: `P4-04` is
the first consumer of statistics and is next in the queue, so this is revisited
when `P4-04` closes — if `P2-01`'s statistics byte estimate binds there, resolve
it; if it does not bind, defer again with that as evidence rather than as
expectation. Re-triaged at the first 2026-09-05 `plan` and **left deferred**
again: `P2-01`'s statistics estimate has still never bound in practice — nothing
between `P3-02` and `P3-06` reads statistics at all — so the trigger the
2026-08-25 deferral named has not fired. Phase 04 is the first consumer, and
`P4-04` is where it can first bind; revisit there, not before.
Re-triaged at the 2026-08-25 `plan` and **left deferred**:
`P2-01` landed with the conservative batched figure and a comment saying so,
exactly as the deferral anticipated, so nothing has changed to make resolving it
worthwhile. Re-triaged 2026-08-24 on the then-current grounds that `P2-01` was
not yet written, so nothing consumed the answer, and the error runs in the
conservative direction. It becomes worth resolving only if `P2-01`'s
statistics estimate turns out to bind in practice. Cheapest probe: request one
id alone and inside a batch and compare the rendered *field sets* per point via
`cmd/spike/shape.go` — no values from the installation need be printed.

### F-18 · The gateway check's single-chokepoint property is documented, not enforced · 2026-08-24

**Kind:** `inconsistency`

**What:** `P1-02` put `checkCommand` at the top of `Manager.Call`
([`internal/ha/manager.go:175`](../../internal/ha/manager.go)), ahead of session
acquisition and encoding, and the comment there asserts "Call is the only route
to callOn, so this is the single place a command can be sent from". That is true
today — `callOn` is unexported and has exactly one caller — but nothing fails if
it stops being true. A second caller added inside `internal/ha` would reach
`session.write` without passing the allow-list, and no test would notice: every
denial assertion goes through `Call`.

**Impact:** No defect today; the read-only guarantee holds as shipped. The cost
is that the project's central security property rests on a comment rather than
on something that breaks when violated — the same shape as the allow-list's
pattern-vs-exact-match hazard the phase notes call out. It is cheapest to close
now, while `P1-07` is already editing the denial path, and it would be a real
defect the first time this package grows a second send site.

**Triage:** `resolved`

**Outcome:** Pinned into `P1-07`'s scope and DoD 2026-08-24. **Closed 2026-08-24**:
the check moved into `session.write`, the function that actually calls
`conn.Write` — not `encodeCommand`, which only builds bytes and would still
have let a caller skip the check by writing pre-built frame bytes directly.
`Call` keeps its early check so denial stays independent of connectivity.
`TestSession_Write_DeniedCommand_NeverReachesSocket` asserts the property by
constructing a `session` directly and calling `write`, bypassing `Call`.

---

### F-19 · Supervisor's ability to pull an App image from a private registry is unverified · 2026-08-24

**Kind:** `unknown`

**What:** The 2026-08-24 App-distribution decision
(`phases/00-spike-foundations.md`) chose a **private** GHCR package referenced
from `addon/config.yaml`'s `image:`. That rests on an assumption nobody has
checked: that Supervisor can authenticate to a private registry when pulling an
App image, and that an owner has a supported way to supply the credential on
Home Assistant OS. Supervisor appears to carry a registries concept, but it was
inferred from memory during planning, not read from source — the same mistake
`P0-08` caught in `addon/Dockerfile`.

**Impact:** Unknown pending verification, and premise-overturning if negative.
If Supervisor cannot pull from an authenticated registry, the private half of
the decision is unimplementable and returns to the owner as a public-vs-private
choice; the published-image half stands either way. If it can, the credential's
shape and its behavior across restarts decide what `P0-11` must document as the
install procedure — a private App that installs with an indistinguishable
"image not found" is a support burden, not a deploy path.

**Triage:** `resolved`

**Outcome:** Planned 2026-08-24 into **`P0-10`**, queued ahead of `P0-11`, which
is `blocked:P0-10` for exactly this reason. **Answered** by `P0-10`
([`docs/research/2026-08-24-supervisor-private-registry-pull.md`](../research/2026-08-24-supervisor-private-registry-pull.md)):
Supervisor does support pulling an App's `image:` from an authenticated
registry, via `DockerConfig`'s `/data/docker.json` (hostname → username/password),
managed at Settings → Add-ons → Registries (`/docker/registries` API,
`ha-config-apps-registries.ts`), independent of the App's repository entry. The
private half of the App-distribution decision stands; `P0-11` is unblocked.
One caveat for `P0-11`'s install documentation: only a *present-but-wrong*
credential surfaces as a clear, typed `DockerRegistryAuthError`; a *missing*
one degrades to a generic `DockerError` carrying the raw registry response
text, indistinguishable at the type level from image-not-found.

### F-20 · The invocation rate limit's numbers are the only unmeasured constants in `P2-01` · 2026-08-25

**Kind:** `unknown`

**What:** `P2-01`'s budget dimensions all carry a measured provenance
([`docs/research/2026-08-24-ha-multi-entity-query-cost.md`](../research/2026-08-24-ha-multi-entity-query-cost.md)),
but the token bucket that answers the DoD's request-storm requirement does not:
`invocationBurst = 10` and `invocationInterval = 500ms`
([`internal/policy/ratelimit.go`](../../internal/policy/ratelimit.go)) are
*derived* from that run's single-call timings (worst in-budget call 339 ms cold
⇒ ~3 back-to-back calls saturate one recorder read stream), not observed. The
2026-08-24 run measured the cost of one call, never a stream of them, so what a
sustained 2/s arrival rate does to a Pi's recorder is unmeasured — the exact
shape of F-14, which the phase's own design note calls "a limit nobody measured
is a guess wearing a constant's name".

**Impact:** Unknown pending verification, and currently inert: nothing calls
`Allow()` yet — the limiter is wired at the MCP invocation boundary, which does
not exist until Phase 03. Both error directions are plausible: too permissive
lets a storm through the mitigation for threat T1, too strict refuses a normal
interactive investigation's opening fan-out. Neither can be judged without a
sustained-arrival measurement against a real recorder.

**Triage:** `resolved`

**Outcome:** Promoted 2026-09-05 at the `plan` the 2026-08-25 re-triage named
as the exact revisit point — `P3-01` closed, so the limiter now runs at a real
invocation boundary and a storm has something to hit. Planned into **`P2-06`**
(`phases/02-policy-privacy-audit.md`), flagged `needs-verify`. **Closed
2026-09-05 by `P2-06`.** `cmd/spike`'s new `probeArrivalRate` streamed a
budget-compliant `history/history_during_period` call (10 ids, 24h — the
2026-08-24 run's largest rung inside both the byte and point caps) at 1/2/4
calls/s, pipelined so it measures contention, not round-trip time
([`2026-09-05-ha-invocation-rate-limit.md`](../research/2026-09-05-ha-invocation-rate-limit.md)):
no measurable recorder-latency or Core-CPU degradation at any tested rate,
including 4/s — double the current sustained limit. `invocationBurst`/
`invocationInterval` are confirmed unchanged, their comment now citing this
note. A first probe cut mis-sized "max-page" as the widest cost-ladder rung
(200 ids/7d, 7.63 MB) — 15× over the normal-read byte cap, a call `Preflight`
would refuse before any shipped tool could issue it — and was caught and fixed
before that run's severe degradation (real, but the shape of a `Preflight`
bypass's cost, not of the arrival limit) was mistaken for the answer.

### F-21 · A client that dies mid-request makes the App exit non-zero · 2026-09-05

**Kind:** `defect`

**What:** Observed while running `P3-01`'s server over real stdio. When stdin
closes *while a request is in flight*, `Server.Run` returns the SDK's
`jsonrpc2.ErrServerClosing` ("server is closing: EOF"), `cmd/server`'s
`run()` does not recognize it, and the process exits 1. A clean disconnect
between requests exits 0. The sentinel cannot be matched: it lives in
`github.com/modelcontextprotocol/go-sdk/internal/jsonrpc2`, so `errors.Is`
against it is not available to code outside the SDK — `main.go`'s `io.EOF`
check does not catch it, and only its message or its JSON-RPC code (-32004)
identifies it.

**Impact:** Cosmetic today, operational under the Supervisor: an App that exits
non-zero is logged as a crash and, with a restart policy, restarted — so a
client that quits at the wrong moment looks like a failing App. It never
corrupts anything and never affects a live session.

**Triage:** `resolved`

**Outcome:** Planned 2026-09-05 into **`P3-08`**
(`phases/03-inventory-tools.md`), which carries the fix this finding proposed —
treat any session-end error after a session was established as a normal shutdown
at INFO, rather than match an unreachable sentinel by message or JSON-RPC code,
both of which an SDK release can change. It sits in Phase 03 because the code is
`P3-01`'s, and is flagged `live-verify`: the defect was found by running the
server, so the fix is not done until a client killed mid-request is observed
leaving exit 0. **Closed 2026-09-05 by `P3-08`.** `internal/mcp.Run` now calls
`srv.Connect` directly instead of delegating to `(*sdkmcp.Server).Run`, and
treats any error after a session was established as a normal shutdown; a real
client killed mid-request was observed leaving the process at exit 0, logging
`"stopped" "reason":"session ended"` at INFO.

### F-22 · `repairs/list_issues` has no P0 probe evidence at all · 2026-09-05

**Kind:** `unknown`

**What:** `P3-06`'s `list_repairs` DoD assumes a native HA Repairs/issues
command exists, is reachable at whatever principal the App runs as, and
returns severity/issue id fields — but unlike every other command this
project allow-lists, no Phase 00 probe ever exercised it. `gateway.go`'s own
rule (its doc comment, and the P1-02 "Depends On" it cites) is that a command
is allow-listed only once "observed answering successfully against live HA" —
`docs/research/2026-08-23-ha-registry-apis.md` and
`2026-08-23-ha-automation-traces.md` cover every other command this phase
needed, including the two (`config/floor_registry/list`,
`config/label_registry/list`) whose *element schema*, not their reachability,
was left unverified. `repairs/list_issues` (the name the architecture doc §9
and §23 use) has neither: not in the allow-list, not in `cmd/spike`, not in
any research doc. Whether it exists under that name on `2026.8.3`, whether it
is admin-gated the way the automation surface turned out to be (P0-05), and
what its element schema looks like are all unestablished.

**Impact:** Unknown pending verification. `list_repairs` cannot honestly be
implemented without either (a) evidence the command is reachable at the
App's principal, sanctioning an allow-list addition the way every other entry
in `gateway.go` is sanctioned, or (b) a decision to ship it permanently
`unsupported` — and that decision is itself premature while the command's
existence is unconfirmed one way or the other.

**Triage:** `resolved`

**Outcome:** **Closed 2026-09-05.** `cmd/spike`'s `probeRepairs`, run by the
owner once with an admin token and once with a non-admin Users-group token,
confirms `repairs/list_issues` exists on `2026.9.0`, answers identically for
both principals (`OK`, 588 bytes, 4-5 ms — unlike the automation surface,
this command is **not** admin-gated), and returns `{issues: [...]}` with
`severity`/`issue_id` among its fields, exactly what the DoD needs. Evidence:
[`docs/research/2026-09-05-ha-repairs-api.md`](../research/2026-09-05-ha-repairs-api.md).
`P3-06` is unblocked: `gateway.go` may now allow-list `repairs/list_issues` on
the same evidentiary footing as every other entry, and `list_repairs` can be
implemented on the next `devflow next` cycle.

### F-23 · `get_automation_traces`' logbook fallback bypasses privacy classification · 2026-09-05

**Kind:** `inconsistency`

**What:** `P3-07`'s `get_automation_traces` degrades, on a permission
refusal, to fallback evidence fetched live via `logbook/get_events`
(`internal/mcp/automation_tools.go`'s `attachAutomationFallback`, backed by
`internal/ha.CoreReader.LogbookEvents`/`MapLogbookEvents`). Unlike every other
tool that surfaces entity-derived text — `list_entities`/`get_entity`'s
`maskEntityState` runs the current state through `internal/redact.Redactor`
keyed by the entity's classification — a `model.LogbookEvent`'s `Message`,
`Name` and `EntityID` cross the response boundary unredacted. A logbook
message routinely embeds the human-readable state transition of whichever
entity triggered it (e.g. "Owner phone changed to home"), so a PRIVATE-
classified entity (`device_tracker`, `person`, …) referenced by an
automation's trigger leaks through the fallback exactly where the profile is
supposed to mask it.

**Impact:** Under the default (mask) or deny privacy profile, a non-admin
deployment's `get_automation_traces` can return PRIVATE entity data
`list_entities`/`get_entity` would have withheld — a real gap in the Phase 02
privacy guarantee, though narrow: it only reaches an agent (a) on an
installation where the App's principal is *not* admin (today's default
deployment is admin, per F-2/F-4's resolution) and (b) for an automation
whose recent logbook entries actually reference a PRIVATE entity.

**Triage:** `resolved`

**Outcome:** Closed 2026-09-05 by `P3-09`. Queued the same day as `P3-09` (phase 03 — Phase 03 simply has open
boxes again), with the masking design settled in the same `plan` as that
phase's `P3-09` decision record: the event is masked whole, keyed by its own
entity's classification, rather than searched for substrings. Ordered after
`P4-04` and before `P4-05`: it is a privacy-guarantee gap, so it outranks a new
feature, but it reaches an agent only on a non-admin deployment (not today's
default, per F-2/F-4), so it does not displace the pointer mid-phase. The fix
landed as designed: `bindGetAutomationTraces` now takes `Profile`/`Secrets`,
and `maskFallbackEvents` masks each event's `Name` and `Message` whole through
`redact.Redactor.MaskedText`, keyed by `policy.ClassifyEntity` of the event's
own entity, while `When` and `ContextID` survive at every classification.

### F-24 · Doc §12.1's example statistics are not self-consistent · 2026-09-05

**Kind:** `inconsistency`

**What:** `docs/HA_Inspector_MCP_Research_and_Architecture.md` §12.1 prints
`"availability_ratio": 0.982` alongside `"total_unavailable": "3h12m"` over
`"period": "7d"`. 11520s of 604800s is 1.905% down, so the ratio those two
numbers imply is 0.98095, not 0.982. Found while building `P4-02`'s fixture
(`test/fixtures/entity_history_7d.json`) to reproduce the example exactly:
every other field matches, the ratio cannot.

Its cadence half does not hold either (found while building `P4-03`,
2026-09-05): `"median_update_interval_s": 31` cannot coexist with
`"state_changes": 412` over `"period": "7d"` — 412 changes a median 31s apart
span about 3.5 hours, not a week; a week at that cadence is ~19500 changes.
The two halves of the example describe different entities. A single doc fix
covers both.

**Impact:** None on the running server — `internal/analysis` computes the
ratio and `P4-02`'s test asserts the computed value, with the discrepancy
recorded in the phase file's decision record. The cost is future confusion:
§12.1 is the shape `P4-04` (`get_entity_statistics`) implements against, and
a reader treating the example as a specification would chase a phantom
rounding bug. A one-line doc fix.

**Triage:** `resolved`

**Outcome:** Closed by `P4-06`, 2026-09-05: §12.1's `availability_ratio`
changed to `0.98095`, `median_update_interval_s` to `1376.5` and
`p95_update_interval_s` to `2578.8` — the values `test/fixtures/entity_history_7d.json`
yields through the real mapper for its 412 state changes over `7d`. All other
fields (`state_changes`, `unavailable_periods`, `total_unavailable`,
`longest_unavailable`) were already correct and untouched.
### F-25 · The command allow-list is wider than the wired tool surface · 2026-09-05

**Kind:** `inconsistency`

**What:** `internal/ha/gateway.go:56-62` allow-lists three recorder-statistics
commands — `recorder/list_statistic_ids`, `recorder/get_statistics_metadata`
and `recorder/statistics_during_period` — and no production code sends any of
them. The only references outside the gateway and its tests are `cmd/spike`,
which is a separate binary that does not go through this gateway. The comment
above them records why they were listed (P0-07: statistics are 1–3 orders of
magnitude cheaper than history), not that anything calls them.

**Impact:** No rule is broken — all three are read-only commands, and permitting
a command nothing invokes sends no bytes. The cost is that the allow-list is
read as the definition of the server's reachable surface, and it currently
overstates it by three entries, with nothing that would notice if an entry
outlived its caller. The same gap would let a future removal leave its entry
behind silently. A test asserting the allow-list matches what the tool layer
can actually reach is the durable fix; deleting the three entries is the
alternative, and would have to be undone the moment a statistics-API source is
wired.

**Triage:** `done`

**Outcome:** **Planned 2026-10-03 into `P8-03`** (`phases/08-v1-release.md`), by the standing decision below: Phase 05 closed without a statistics-API call site, so the three entries are deleted and `TestGateway_AllowList_EveryEntryHasACaller` asserts the property durably. Closed 2026-10-03 by `P8-03`; the check found six more uncalled entries, filed as F-40. The same check exposed a larger case — the whole Core REST adapter — filed as F-38. Re-triaged at the 2026-09-05 Phase 05 `plan` and **left deferred** on the
shared F-17 trigger, which Phase 05's boxes do not fire. Standing decision for
the next `plan`, as this finding's own text anticipated: if Phase 05 closes
without a statistics-API call site, the question becomes deletion of the three
entries plus the "allow-list matches the reachable surface" test — queued
then, not deferred a third time. Open, filed at the third 2026-09-05 `plan`. Deferred on the same
trigger as F-17 — the first production `Preflight(policy.SourceStatistics, …)`
call site — because that event resolves the discrepancy for the statistics
three by giving them a caller, and is also the moment the "allow-list matches
the reachable surface" assertion would be cheapest to write against a surface
that has stopped moving. If Phase 05 closes without such a call site, the
question becomes deletion rather than a test, and should be re-triaged then.

### F-26 · `find_stale_entities`' budget class has no real-installation measurement behind it · 2026-09-05

**Kind:** `idea`

**What:** `P4-05` implements `find_stale_entities` at `ClassNormalRead`
(`policy.LimitsFor(ClassNormalRead).MaxHARequests` = 20), matching
`catalog.go`'s existing rows but not its own comment, which names the
`find_*` pair as the likely candidate for `ClassComposite`'s wider budget "with
the measurement that justifies it". No such measurement exists: judging
cadence costs one recorder read per entity (P4-03), so a scan over an
installation with more than 20 matching entities truncates after 20 —
reported honestly via `Scanned`/`Truncated`/`NextCursor`, never as a silent
partial answer, but still a real ceiling on how much of an installation one
call can cover before the caller must resume with a cursor.

**Impact:** Unknown pending verification. `ClassComposite` would roughly
double `MaxHARequests` (to 50, doc's own unmeasured default — same caveat
P4-02's decision record already notes for both classes' request counts) and
double the byte/point ceilings, letting one call cover more of an
installation before truncating. Whether that trade is worth composite's other
consequence — halving how many `find_stale_entities` calls fit in a session
next to every other tool sharing the same invocation-rate limit — is exactly
the kind of number CLAUDE.md §26 says should come from measurement, not
guesswork, and no real installation has exercised this tool yet.

**Triage:** `done`

**Outcome:** **Queued 2026-09-05 as `P5-10`**, last in Phase 05's queue. Widened by one
step in the queueing: the same measurement session also covers the two
`analyze_*` tools' `ClassComposite` budget, which is unmeasured for exactly the
same reason. It is last because measuring composite cost requires the composite
tools to exist (`P5-06`), and one session on a real installation answers both
halves. `P5-10` may keep the current classes — the DoD requires the report
either way, and forbids a class changing without one. Closes when `P5-10`
closes.

**Resolved 2026-10-03 by `P5-10`:** measured ([research](../research/2026-10-03-composite-budget-measurement.md)); D-05-10 keeps both classes. The one-read-per-entity cost is F-36.

### F-27 · `via_device_id` is a coordinator star, so "shared parent" is vacuous for Zigbee · 2026-09-05

**Kind:** `defect`

**What:** `P5-01` established
(`docs/research/2026-09-05-zigbee-mesh-metric-normalization.md`) that both
Zigbee integrations populate the device registry's `via_device_id` as a flat
star to the coordinator/bridge, not as a mesh routing parent. ZHA does it
explicitly — `homeassistant/components/zha/entity.py` `device_info` (core
`2026.8.3`, ~L140–148) sets `via_device_id` to the coordinator's device id for
every device whose ieee differs from the coordinator's. The owner's
Zigbee2MQTT installation shows the same N−1-of-N signature (27 of 28
populated).

D-05-3 decided that an outage cluster is annotated with what its members share
— "device, `via_device` parent, config entry, area" — and `P5-04`'s and
`P5-08`'s DoDs both treat a shared `via_device` parent as meaningful evidence
(`P5-08`: "a fixture where two devices share a parent produces a
topology-annotated cluster, and one where they do not produces the same time
cluster *without* the topology claim").

For Zigbee, every device shares that parent. The annotation is not merely weak,
it is vacuous: it fires on every Zigbee cluster and distinguishes nothing.

**Impact:** A cluster of Zigbee entities would carry a "these share a
`via_device` parent" annotation that is true of the whole network. That is
exactly the correlation-presented-as-cause this phase's first design note and
ADR-010 exist to prevent, and it would be *generated by our own code*, not by
an LLM misreading it — the failure mode D-05-1 hardens the types against,
arriving through the annotation instead. `P5-08`'s DoD as written is
satisfiable by a fixture while being unreachable in reality, so the test would
pass and the tool would still mislead.

**Triage:** `done`

**Outcome:** (1) settled by `P5-04`, 2026-10-03: a star parent is withheld
from `Shared` and named in `Withheld` (rule in the phase file under `P5-04`).
`P5-08`'s DoD now names the rule. Stays open until `P5-08` closes, which also
owns (2). Original outcome follows.
Open. Belongs to `P5-04` (the annotation) and `P5-08` (the DoD),
both still ahead in the queue, so it is queued rather than blocking: `P5-01`
did not need it, and `P5-04` cannot avoid it. Two things to settle there —
(1) whether `via_device` is annotated at all when its cardinality across the
candidate set is 1, and (2) whether the real Zigbee neighbour table (ZHA's
`neighbors` in `zha/devices`; Zigbee2MQTT's bridge topology) is reachable
inside the gateway allow-list, or whether mesh-parent evidence is simply
`MissingEvidence` in v1. One live measurement narrows (1) decisively and is
already wired: `cmd/spike`'s `probeMesh` now reports the number of *distinct*
`via_device_id` values per domain and names the star, so the owner's next
`cmd/spike` run confirms the 27 point at one bridge rather than several
routers.
(2) planned 2026-10-03: the neighbour table is outside the gateway
allow-list (D-05-5 rejected `zha/devices`; Zigbee2MQTT's topology is MQTT, not
an HA API), so it ships as a `not_exposed` `missing_evidence` row in `P5-16`.
F-27 closes with `P5-08`. Resolved by `P5-08` (2026-10-03): the e2e test asserts a partial-parent topology claim, none without a parent, and the coordinator star in `withheld`.

### F-28 · Long outages can chain unrelated ones into one cluster · 2026-10-03

**Kind:** `unknown`

**What:** `P5-04`'s sweep (`internal/analysis/correlation.go`,
`sweepClusters`) joins windows by overlap, so grouping is single-linkage: one
entity down for six hours joins every outage that starts inside those six
hours into one cluster, even when they share nothing else. `P5-04` removed the
extreme case — a window down for the *whole* observed period goes to
`UnavailableThroughout` — but a long, partly observed outage still chains.
The time cluster is still true as stated ("these overlapped"); the cost is
that a bridged cluster's members share less, so its `Shared` list thins and a
real mass outage inside it gets diluted.

**Impact:** Unknown pending verification: whether long outages co-occur with
the short mass outages §13.2 and `P5-09` look for, often enough to matter, is
a property of real recorder data nobody has looked at. If they do, the fix is
a bounded rule (e.g. a long window joins but does not extend a cluster), which
is a change to D-05-3 and wants its own decision.

**Triage:** `done`

**Outcome:** Open. Observe alongside `P5-10`'s live measurement (the same
`cmd/spike` run), before `P5-09` asserts on a mass-outage cluster.

**Observed 2026-10-03** ([research](../research/2026-10-03-composite-budget-measurement.md)): four clusters on one installation, each 4 entities / 4 periods, spans 11–149 s (0% of the period). No long outage was in the window, so chaining was neither seen nor ruled out. D-05-3 stands; this reopens only if a real installation shows a bridged cluster. Closed by `P5-10`.

### F-29 · `History` was never wired in `cmd/server`, so four tools shipped unimplemented · 2026-10-03

**Kind:** `defect`

**What:** `cmd/server/main.go` built `mcp.Options` without `History`, so `get_entity_history`, `get_entity_statistics` and `find_stale_entities` stayed bound to `bindNotImplemented` in the real binary while their unit tests (which inject fakes) passed. Found while wiring `analyze_entity_health`, which needs the same reader.

**Impact:** Phase 04's tools were green but unreachable in the shipped App; no test exercises `cmd/server` wiring.

**Triage:** `done`

**Outcome:** Fixed in `P5-05` by setting `History: core`. A wiring test for `cmd/server` was not added; `P5-07`'s end-to-end run is the natural place to catch a recurrence.


### F-30 · `P5-07` has no producer for automation hypotheses and no dependency source · 2026-10-03

**Kind:** `scope`

**What:** `P5-07`'s DoD asks for ranked, evidence-citing hypotheses for "why did this automation not run", with a traces-absent branch strictly lower in confidence. Two inputs it presumes do not exist. (1) `model.Automation` (`internal/model/automation.go`) carries only `TriggerCount`/`ConditionCount`/`ActionCount`, so "identify trigger / condition / action dependencies" (doc §13.1) has no entity ids to walk to history/statistics. (2) Nothing in `internal/analysis` analyzes an automation: `AnalyzeEntityHealth`/`AnalyzeIntegrationHealth` never see traces, `last_triggered` or logbook, so no confidence can differ between the traces and fallback branches. A test alone cannot close the box; it needs a new analysis unit (trace/fallback evidence → hypotheses via `ConfidenceFor`) and a dependency extraction from `automation/config`, with a decision on how much config body is exposed (F-12 trace privacy applies).

**Impact:** Box is larger than written and holds an unsettled design choice (dependency extraction vs. raw config exposure; where the hypothesis producer lives). `P5-08`/`P5-09` are unaffected.

**Triage:** `done`

**Outcome:** Planned 2026-10-03 (`devflow plan`): owner decided **D-05-6** (a twenty-first tool, `analyze_automation_health`) and **D-05-7** (ids-only dependency extraction in the mapper; `search/related` recorded as fallback, F-32). Became `P5-11` (dependencies), `P5-12` (analysis, 🧠), `P5-13` (tool) and the reduced `P5-07` (e2e). **Resolved 2026-10-03** when `P5-07` closed.

### F-31 · No evidence source tells "HA restarted" from "one integration failed" · 2026-10-03

**Kind:** `unknown`

**What:** `P5-09`'s DoD requires the two fixtures to be distinguished by evidence. Nothing in `internal/analysis` observes an HA restart today (`grep -i restart internal/analysis` finds only a comment in `confidence.go`). Candidate source: the logbook's Home Assistant start/stop entries via `logbook/get_events`, already allow-listed for the F-11 fallback — whether they are present, and in what shape, on the current HA release is unobserved. A cluster spanning many config entries at once is a second, structural signal that needs no new source.

**Impact:** Unknown pending verification. If the logbook carries start/stop, `P5-09` is a bounded addition; if not, "HA restarted" rests on the cross-entry cluster alone and its confidence must say so.

**Triage:** `done`

**Outcome:** Open. Observed in `P5-10`'s `cmd/spike` session (with F-28), before `P5-09` is built — the queue now orders `P5-10` ahead of `P5-09` for this reason.

**Observed 2026-10-03** ([research](../research/2026-10-03-composite-budget-measurement.md)): the logbook carries `homeassistant`-domain `started`/`stopped` rows, readable with no `entity_ids`. Unfiltered it is 45 672 rows / 10.8 MB for 7d, ~10× the composite byte cap, and the shipped command always sends `entity_ids`. `P5-09` must bound the window and change the command. The unknown is answered; the finding closes with `P5-09`.

**Closed 2026-10-03 by `P5-09`:** ±5 min probe windows per cluster onset, lifecycle rows only; see the phase 05 box.

### F-32 · `search/related` as the fallback dependency source for automations · 2026-10-03

**Kind:** `idea`

**What:** D-05-7 chose mapper-side extraction of `entity_id`/`device_id`/`area_id` from `automation/config`. HA's own `search/related` (the "Related" tab) computes the same relations itself and would absorb future config syntax without code changes here. Its admin gate, response shape, Pi cost and whether "related" is wider than "depends on" are all unverified.

**Impact:** None today. Becomes worth a `verify` cycle if real automations show the mapper missing constructions (rising `UnextractedRefs` on non-template steps, or a known dependency absent).

**Triage:** `defer`

**Outcome:** Recorded as the owner's chosen fallback (D-05-7). Re-triage at each `plan`; trigger is evidence the mapper misses dependencies. Re-triaged 2026-10-03 `plan`: trigger not fired, left deferred.

### F-33 · Should the server help write fixes or new automations? · 2026-10-03

**Kind:** `idea`

**What:** Raised by the owner while planning `P5-07`: once phase 05 pinpoints why an automation failed, the next ask is help writing the fix or a new automation. That is proposal territory — phase 06, gated (ADR-011) — and this binary stays read-only regardless.

**Impact:** None on v1. A scope question for the phase 06 gate decision.

**Triage:** `defer`

**Outcome:** Noted in phase 06's gate decision entry as a topic to discuss when that decision is taken. Not a commitment.

### F-34 · A non-admin principal gets no automation hypotheses at all · 2026-10-03

**Kind:** `inconsistency`

**What:** `P5-07`'s degraded branch (F-11) promises hypotheses from `last_triggered` + logbook + `context_id`. But `automation/config` and `trace/*` are admin-gated together (P0-05), so a real non-admin principal loses the dependency list along with the traces, and `AnalyzeAutomationHealth` has nothing to overlay runs on: `TestInvestigation1_NonAdmin_…` asserts zero hypotheses and both sources named in `missing_evidence`. The "strictly lower confidence" comparison is only reachable when config is readable and traces are not, a combination HA does not produce.

**Impact:** Honest (rule 7) but thin: the non-admin path reports what is missing and nothing else. Rare in practice — the App's principal is admin (F-3 closing note) — so low urgency.

**Triage:** `defer`

**Outcome:** Open. Re-triage if a non-admin deployment matters; F-32 (`search/related`) may supply dependencies without admin — unverified. Re-triaged 2026-10-03 `plan`: trigger not fired, left deferred.

### F-35 · `P5-08` assumes three producers that do not exist · 2026-10-03

**Kind:** `scope`

**What:** The box is written as an end-to-end test (like `P5-07`), but its chain has gaps no test can walk. (1) `OutageCluster.Shared`/`Withheld` (the topology annotation, F-27) are read only by `correlation_test.go`; `clusterEvidence` (`internal/analysis/correlation.go:205`) emits measurements only, so neither `analyze_integration_health` nor any tool response carries "these members share parent X". (2) Nothing outside `cmd/spike/mesh.go` reads LQI/RSSI: D-05-5's flat analyzer and hint table are not implemented in `internal/`, so "mesh-metric evidence read the way `P5-01` established" has no code to exercise. (3) Nothing emits the host-evidence (USB resets, dmesg — ADR-012) `MissingEvidence` row; only the model's doc comment mentions it. Same shape as F-30 for `P5-07`.
**Impact:** Closing `P5-08` as a test-only box would assert the cluster-level facts already covered in `correlation_test.go` and tick a DoD ("topology-annotated cluster", mesh evidence) the tool output cannot show. Real work: surface topology in cluster evidence (a model/shape decision under D-05-1), implement the D-05-5 analyzer, add the host-evidence missing row.
**Triage:** `done`
**Outcome:** Planned 2026-10-03 → `P5-14` (cluster topology, D-05-8), `P5-15` (mesh-metric evidence, D-05-9), `P5-16` (privileged-host and neighbour-table rows), then `P5-08` reduced to the e2e test. Closes with `P5-08`.
 Resolved by `P5-08` (2026-10-03): `P5-14`…`P5-16` and the e2e test all closed.
### F-36 · Staleness costs one recorder read per entity; statistics would be one batched call · 2026-10-03

**Kind:** `idea`
**What:** `P5-10` measured `find_stale_entities` at 20 requests / 20 entities per page ([research](../research/2026-10-03-composite-budget-measurement.md)): the cadence judgment reads history per entity, so covering 521 entities takes 27+ calls whatever the class. `recorder/statistics_during_period` answers many ids in one call and is 1–3 orders of magnitude cheaper (P0-07), but only for entities with compiled statistics, so it is a partial replacement.
**Impact:** Unknown pending verification: how many of an installation's entities have statistics, and whether hourly buckets can judge cadence at all.
**Triage:** `defer`
**Outcome:** Re-triaged at the 2026-10-03 `plan` and **left deferred** (owner): no measured pain, a partial gain (only `state_class` entities have statistics) and a risk of reading a frozen sensor as alive from hourly rows. Trigger: v1 usage data showing full staleness scans are needed often and too slow — then `verify` first. Recorded by D-05-10 as the fix that would change the scaling. Re-triage at the next `plan` after Phase 05 closes.

### F-37 · No MCP client can reach the server once it runs as an App · 2026-10-03

**Kind:** `defect` (was `unknown` until verified 2026-10-03)

**What:** Found at the 2026-10-03 `plan` while scoping v1.0. Phase 01 decided stdio only, "connected to the process's stdin/stdout by whoever starts it"; `cmd/server/main.go` only knows the Supervisor proxy URL, so it runs nowhere but inside the App. Under Supervisor the starter is Supervisor: `addon/config.yaml` declares no `stdin:`, and `docs/INSTALL.md` ends at "Install" with no connection step. Expected, unverified: the process reads EOF at once and exits 0, leaving the App stopped. Every phase 05 journal entry says "not observed against a live HA"; `cmd/measure` ran the tools in-process, off-box.

**Impact:** Confirmed: v1 as packaged is installable but unusable by any client, and phase 06's "v1 usage data" cannot exist.

**Triage:** `done`

**Outcome:** Planned 2026-10-03 into `P8-01` (observe), `D-08-1` (owner chooses the client path on that evidence) and `P8-02` (implement it). D-08-1 decided 2026-10-03: HTTP inside the App; re-planned into `P8-08` (security review), `P8-02` (transport), `P8-09` (packaging + client on the Pi). Closes when `P8-09` closes. Closed `done` by `P8-09` (2026-10-03): App stays up, real client works over the LAN.

**Verification (2026-10-03, `P8-01`):** confirmed. With no stdin the process exits 0 ~65 ms after start, off-box and on the Pi, and stays stopped (watchdog off; no restart loop). With stdin held it serves `initialize`/`tools/list` correctly (off-box). `docker exec -i` from the SSH App is unavailable as shipped (`docker: command not found`). Not tried on the Pi: `stdin: true`. Evidence: `docs/research/2026-10-03-app-under-supervisor.md`.

### F-38 · The Core REST adapter is linked in but never constructed · 2026-10-03

**Kind:** `inconsistency`

**What:** Found checking F-25's premise for routes. `internal/ha/rest.go`'s `RESTClient` (`P1-03`) and its five allow-listed routes have no caller: `cmd/server` never calls `NewRESTClient`, and the routes are referenced only from `rest.go` itself. Every reader since phase 01 went over the WebSocket.

**Impact:** No rule broken — it is GET-only and unreachable. But it is dead code (CLAUDE.md), and by ADR-008's own reasoning a linked-in HTTP client is surface; the allow-list overstates the reachable surface by five routes, the same gap F-25 names for three commands.

**Triage:** `done`

**Outcome:** D-08-2 (delete, not keep as a fallback); planned into `P8-07`. Closed 2026-10-03 by `P8-07`: `rest.go`, the five routes and `validateEntityID` are gone.

### F-39 · The released binary reports `0.0.0-dev`, whatever the image tag · 2026-10-03

**Kind:** `defect`
**What:** `Dockerfile` builds with `-ldflags="-s -w"` and no `-X main.version=…`; `cmd/server/main.go` keeps `var version = "0.0.0-dev"`. Observed on the Pi: the 0.9.0 image logs `"version":"0.0.0-dev"` (docs/research/2026-10-03-app-under-supervisor.md).
**Impact:** the version in the startup log and the MCP `serverInfo` never matches `addon/config.yaml`, so a support report cannot say which build ran. Small; matters from v1.0.

**Triage:** `done`
**Outcome:** planned 2026-10-03 into `P8-10`; the version comes from `addon/config.yaml` (single source of truth), not a second literal. **Closed 2026-10-03 by `P8-10`.**

### F-40 · Six more allow-listed commands have no production caller · 2026-10-03

**Kind:** `inconsistency`
**What:** `TestGateway_AllowList_EveryEntryHasACaller` (P8-03) found `CommandAuthCurrentUser`, `CommandEntityRegistryListForDisplay`, `CommandEntityRegistryGet`, `CommandCategoryRegistryList`, `CommandTraceGet` and `CommandTraceContexts` referenced by no production file outside `gateway.go`. They are exempted by name in `uncalledAllowListEntries` (shrink-only: the test fails when an exempt entry gains a caller).
**Impact:** the same overstated-surface gap as F-25, six entries. All read-only. Whether each is dropped or is waiting for a planned reader (`trace/get`, `auth/current_user` for admin detection) needs a per-entry call.

**Triage:** `done`
**Outcome:** D-08-3 (drop all six; a future reader re-adds its entry with its caller); planned into `P8-11`, closed 2026-10-03: six entries dropped, exemption set deleted.

### F-41 · Which client paths to the App actually work is unverified · 2026-10-03

**Kind:** `unknown`
**What:** D-08-1 rests on three unobserved facts: (1) whether `docker` is absent in the SSH App only because of its protection mode (Info page not read); (2) whether `stdin: true` plus a Supervisor attach path lets a client reach the App's stdio (never tried, needs a new image); (3) whether the 17:03:28Z start was manual. Owner asked for further checks in a fresh Opus session before deciding.
**Impact:** unknown pending verification. It decides which of D-08-1 (a)–(d) are real options, and so the shape of `P8-02`…`P8-06`.

**Triage:** `done`
**Outcome:** run `devflow verify` (evidence on default model, interpretation on Opus); then return to D-08-1 with the findings.
**Verification (2026-10-03, Opus, from source):** (1) answered — the official SSH App declares no `docker_api` at all; protection mode is irrelevant. Only the community "Advanced SSH" App has Docker, with protection off (host-root). (2) answered, **option (d) void** — Supervisor's `POST /apps/{app}/stdin` writes and closes; stdout returns to no caller, only to the log. (3) moot once (d) is void. Ingress is cookie-session only, not an MCP client path. HA's own `mcp_server` is a Core integration on `/api/mcp` (stateless Streamable HTTP, HA OAuth/LLAT, admin by default). Evidence: `docs/research/2026-10-03-mcp-client-paths.md`. D-08-1 is now a pure owner decision among (a), (b), (c), (e).

### F-42 · In the App, the privacy profile and log level cannot be set · 2026-10-03

**Kind:** `inconsistency`
**What:** `cmd/server/main.go` reads `HA_INSPECTOR_PRIVACY_PROFILE` and `HA_INSPECTOR_LOG_LEVEL` from the environment only; `addon/config.yaml` has `options: {}` / `schema: {}`, and Supervisor passes App options only through `/data/options.json`. So on the Pi the profile is always `mask` and the level always `info`. CLAUDE.md "Configuration": "Budget limits and the privacy profile are configurable". Found by `P8-08` while settling D-08-9, which introduces the first options-file read (`http_secret`).
**Impact:** the owner cannot pick `deny`/`allow` or turn on `debug` for the installation v1 ships to; `P8-05`'s acceptance walk cannot exercise a non-default profile on the Pi. Cheap to close once D-08-9's options-file reader exists — the same reader, two more keys — but that widens `P8-02`/`P8-09`, which is `plan`'s call, not this review's.

**Triage:** `done`
**Outcome:** D-08-12 (owner, 2026-10-03: profile + log level as App options; budget limits stay constants, CLAUDE.md corrected); planned into `P8-12`; `P8-12` closed 2026-10-03 — resolved.

### F-43 · TLS for the HTTP transport · 2026-10-03

**Kind:** `idea`
**What:** D-08-11 ships plain HTTP: the bearer secret crosses the LAN in clear. Accepted for v1 on D-08-1's LAN-only, closed-by-default, read-only-blast-radius bound.
**Impact:** a passive LAN sniffer can read the secret and call the read-only tools under the privacy profile. Nothing to reach beyond that. Becomes material the day remote access (Nabu Casa, reverse proxy) is reopened, which is where TLS should terminate.

**Triage:** `defer`
**Outcome:** re-triage when remote access is reopened (out of v1 per D-08-1). **Re-triaged by `P10-01` (2026-12-03): stays `defer`.** Once Phase 10 lands, a sniffed secret also reads Core/Supervisor/host/App logs, dashboard config and MQTT payloads. What it can reach grows in *privacy*, not in *control*. Secrets are stripped under every profile, and identifiers are tokenized under `mask`/`deny` (D-10-3). No tool reaches a write, and neither the `manager`-role token nor the broker password ever leaves the process (architecture doc §4 T11, T14). Under `allow`, though, the reach now includes raw addresses and registry names in log text, which v1.1 never returned. The trigger is unchanged (remote access reopened), plus one more: any Phase 10 tool found returning unscrubbed secret-shaped text. Owner may overturn at review.

### F-44 · Budget limits as installation-level options · 2026-10-03

**Kind:** `idea`
**What:** D-08-12 keeps budget limits (`internal/policy/budget.go`, `ratelimit.go`) as measured constants in v1 and corrects CLAUDE.md, which claimed they were configurable.
**Impact:** none today. An installation much larger or smaller than the measured one might want different limits; an option would also let an owner lift them past anything measured, so it needs bounds derived from measurement.

**Triage:** `defer`
**Outcome:** re-triage on v1 usage data (D-08-12).

### F-45 · `get_system_health` answers all-empty with no unsupported marker on the live installation · 2026-10-04
**Kind:** `defect` (filed `unknown`; cause established by `verify` 2026-10-04)
**What:** `P8-05`, live call to `get_system_health` through the connected `ha-inspector` server: every field empty or zero (`CoreVersion`, `Hostname`, `Arch`, disk, `SupervisorVersion` all `""`/`0`), `Healthy:false`, `Supported:false`, but `Unsupported:false`, `UnsupportedReason:""`, `Partial:false`. `internal/mcp/system_tools.go:159` marks a failed read `Unsupported` with a reason, so the readers returned no error yet no data. In the same minute `get_system_overview` returned full Core data and `analyze_integration_health` cited a `supervisor_resolution` item (`issues:0`) — which may be zero-valued too. Unknown: whether this server is the Pi build or a local one, which version, and whether the Supervisor envelope decodes to zero values without an error.
**Impact:** unknown pending verification. If the Pi build does this, an empty answer reads as a healthy host — a rule-7 breach (never fabricate; empty ≠ could not check) — and §21's "unsupported APIs fail explicitly" does not hold.
**Triage:** `done`
**Outcome:** `verify` run 2026-10-04 (default model; evidence in `docs/research/2026-10-04-supervisor-response-shape.md`). The Pi is the build in question (0.9.2, audit lines match). Cause, observed 2026-10-04 (owner's `ha info --raw-json` shows only `data`/`result` at the top, every field under `data`): every Supervisor mapper decodes the body's top level, nothing unwraps the Supervisor's `{"result","data"}` envelope, and `encoding/json` returns zero values with no error — so nothing reaches `markUnsupported`. Wider than this tool: live `list_apps` also returns `Items:[]`, `Unsupported:false` on an installation with several Apps. The tests share the mapper's assumption (hand-written flat bodies, no Supervisor fixture). Fix is a task for `plan` — start from a captured real response as a fixture, and make the mappers fail loudly on a body with none of the expected keys. `P8-06` stays blocked. **Planned 2026-10-04:** became `P8-13` (D-08-13 envelope in `get`, D-08-14 required keys); **Closed 2026-10-04:** `P8-13` landed and observed on the Pi (0.9.3): `get_system_health` returns Core version, disk and resolution figures; `list_apps` lists the installed Apps.

### F-46 · Audit records show `result_bytes:0` and `ha_requests:0` for most tools on the Pi · 2026-10-04
**Kind:** `defect`
**What:** `P8-05`, App log of 0.9.2 on the Pi, 2026-10-04 14:17–14:18Z: `list_integrations` (35 items returned), `get_system_overview`, `list_repairs` and `get_system_health` all audit `result_bytes:0`; the first three read Core yet `ha_requests:0` (a cache hit would explain the count, not the bytes). `analyze_integration_health` audits `ha_requests:10`, `result_bytes:2167`. Unknown whether bytes are only measured for text content while these tools return structured content, and whether `ha_requests` counts only budget-charged calls.
**Impact:** confirmed: audit `ha_requests`/`result_bytes` are right only for the tools that charge the budget themselves; every `list_*`/`get_*` inventory tool, overview, health and repairs read 0. §21 says audit records invocation cost; if the figure is wrong for most tools the audit under-reports exactly what an owner would use it for.
**Triage:** `done`
**Outcome:** settle with F-45's `verify`; this is the audit-side half of the same live observation. Not settled by that run; queued as its own `verify` after `P8-13` (2026-10-04 `plan`), so `get_system_health`'s figures are read on a build that returns data.
**Verified 2026-10-04:** `verify` answered it — cost figures are whatever handlers charged, and 8 of 14 tool files never charge; `internal/ha` counts nothing. Evidence: `docs/research/2026-10-04-v1-acceptance.md` (last entry). Needs `plan` to turn into a task (count centrally vs. per tool).
**Planned 2026-10-04:** D-08-16 (count requests at the two wire seams via a context meter) and D-08-17 (measure `result_bytes` from the returned result) → `P8-15`, `P8-16`. Closes when both close.
**Closed 2026-10-04:** `P8-15` (requests counted at the wire seams) and `P8-16` (`result_bytes` measured from the result) both landed.

### F-47 · `get_automation_traces` empty and not marked unsupported for a just-triggered automation · 2026-10-04
**Kind:** `defect`
**What:** `P8-05`, live on the Pi (0.9.2), 14:39Z: `list_automations` reported an enabled automation with `LastTriggered` 14:37:14Z (after the Core restart); `get_automation_traces` for it returned `Items:[]`, `Unsupported:false`, `Partial:false`. Unknown whether HA keeps no trace for that run (storage off, trace limit 0), whether the adapter's read returned nothing without an error, or whether "no trace" is correct. One automation checked.
**Impact:** `get_automation_traces` returns an empty, unmarked list for every automation with a config id that differs from its object id (all three sampled) — an agent concludes "never ran" (rule 7). §21 "supported automation execution evidence" has no live pass; if the adapter answers empty where it cannot read, an agent concludes "never ran" (rule 7).
**Triage:** `done`
**Outcome:** `verify` with F-45 — same shape of symptom (empty, no marker) on the same build. F-45's `verify` ruled the Supervisor cause out (traces go through the Core WebSocket); queued as its own `verify` (2026-10-04 `plan`).
**Verified 2026-10-04:** premise void — the adapter likely keys `trace/list` by the entity's object id, but HA keys by the automation's config id (`get_automation` shows `ID` ≠ object id; fixtures' `item_id` is the config id). Three recent automations all empty. Wire reply not directly observed. Evidence: `docs/research/2026-10-04-v1-acceptance.md`. Reclassified `defect`; needs a `plan` task (resolve config id, test with a fake HA that rejects the object id) before `P8-06`.
**Planned 2026-10-04:** D-08-18 (key `trace/list` by the config id; no id → `unsupported`) → `P8-17` (`live-verify`). Closes when it closes.
**Closed 2026-10-04:** `P8-17` landed; live on the Pi (0.9.4), traces for two automations returned runs starting at their `LastTriggered`.

### F-48 · Protection mode cannot be read from the HA UI on 2026.9.4 · 2026-10-04
**Kind:** `unknown`
**What:** `P8-05`, read in Chrome: the App's Info page has no Protection mode switch; the profile page has no Advanced mode toggle; the App menu holds only Uninstall. The page shows an AppArmor badge and no "protection disabled" warning. §21 asks for "under protection mode" and the phase box for the manifest "as installed"; neither is directly observed.
**Impact:** unknown pending verification. The walk's row 1 rests on indirect evidence. Cheapest direct read is Supervisor's App info (`protected`), which this build does not call and the allow-list does not permit.
**Triage:** `done`
**Outcome:** `verify`d 2026-10-04 (owner's SSH read, `docs/research/2026-10-04-v1-acceptance.md`): `protected: true`, AppArmor profile, `host_network`/`full_access`/`docker_api` false, `privileged []`, `hassio_role default`, port closed — installed manifest matches the repo. Answered; no task needed. §21 rows 1 and 2 pass.

### F-49 · Five Supervisor routes are allow-listed with no production caller · 2026-10-04
**Kind:** `inconsistency`
**What:** found at the 2026-10-04 `plan` while placing F-45's fix. `internal/ha/gateway.go:128-133` allow-lists `/network/info`, `/hardware/info`, `/jobs/info`, `/addons/self/info`, `/supervisor/ping`; their only users are raw readers in `internal/ha/supervisor.go` (`NetworkInfo`, `HardwareInfo`, `JobsInfo`, `AddonSelfInfo`, `Ping`, plus raw duplicates `Info`, `OSInfo`, `HostInfo`, `ResolutionInfo`, `AddonSelfStats`) that no non-test code calls. `TestGateway_AllowList_EveryEntryHasACaller` passes because it counts a constant's mention, not a call. `P8-03`/`P8-11` cleaned only the WebSocket half.
**Impact:** the allow-list overstates the reachable surface by five routes (D-08-2/D-08-3's reasoning), and the reachability test gives false assurance for the Supervisor half. No route is mutating; no exposure today.
**Triage:** `done`
**Outcome:** `P8-14` (D-08-15) closed 2026-10-04: five routes and ten raw readers dropped; the reachability test now counts a Supervisor route only through a method called outside `internal/ha`.

### F-50 · Audit status is `success` for tool calls that return an `IsError` result · 2026-10-04
**Kind:** `defect`
**What:** `internal/mcp/middleware.go` sets `rec.Status` from the Go error only. The SDK reports argument-validation failures as a `*CallToolResult` with `IsError: true` and a nil error, so the audit records `status: success` (seen in `TestInvocation_ErrorResult_AuditsZeroBytes`: `get_entity` with an empty `id`). Found during `P8-16`.
**Impact:** the audit trail shows a refused or failed call as a success, so an owner reading it cannot tell failures from answers. It affects every tool whose input fails validation. No data exposure.
**Triage:** `done`
**Outcome:** planned 2026-10-04 as `P8-18` (D-08-19). Wider than filed: the SDK's typed `AddTool` turns *every* handler error into an `IsError` result, so not-found, policy-denied and budget-exceeded inside a tool all audit `success`, and the error text reaches the agent without `redactor.Error`. The fix reads `GetError()` and treats it as a returned error for both. Closed `done` by `P8-18`, 2026-10-04.

### F-51 · No root README to carry the v1.0 status line · 2026-10-04
**Kind:** `inconsistency`
**What:** `P8-06` asks that "README's status line says v1.0"; `git ls-files` shows no root `README.md` (only `docs/reference/README.md` and `docs/research/README.md`). The repo is public.
**Impact:** the public landing page is empty; the box clause could not be met. No functional effect on the release.
**Triage:** `done`
**Outcome:** planned 2026-10-04 as `P8-19` (D-08-20: short landing page, owner's choice); closed by `P8-19`, 2026-10-04.

### F-52 · Public repository has no LICENSE · 2026-10-04
**Kind:** `scope`
**What:** `git ls-files` shows no `LICENSE`/`COPYING` at the root; the repo is public. Noticed while planning F-51.
**Impact:** without a license the code is all-rights-reserved by default — others may read it but not legally reuse, fork-and-modify or contribute under clear terms. No functional effect.
**Triage:** `defer`
**Outcome:** owner chose 2026-10-04 to defer; README stays silent on licensing (D-08-20). Re-triage when the owner picks a license.

### F-53 · Automation tools expose structure, not logic · 2026-10-04
**Kind:** `idea`
**What:** `get_automation` returns only `mode`, trigger/condition/action *counts* and dependency ids (`internal/model/automation.go:5-8`, D-05-7); `get_automation_traces` returns only the `trace/list` index, not `trace/get`'s per-step detail (F-12). Asked live why the air-conditioning automations behave as they do, an agent could only report "I could only review the structure … not their logic" — it can't see a threshold, a time window, a target service or which condition stopped a run. Proposal: (a) a typed, grammar-extracted logic view in the mapper — trigger platform, condition kind, `entity_id`, numeric `above`/`below`, `at`/`after`/`before` times, action service name and typed service fields (e.g. `hvac_mode`), with templates and free-text fields marked `template`/`withheld` and never rendered; (b) per-step trace outcomes from `trace/get` (step path, result such as `condition: false`, error code) with the embedded entity states dropped in the adapter.
**Impact:** the server's headline job, explaining why an automation misbehaves, stops at "here is what it touches". Today the workaround is the owner pasting the YAML into the chat. Cost of the change: it widens what HA-authored content reaches the agent (rule 6 / threat T2: an alias, a template or a string field is attacker-shapeable text), needs a privacy-profile decision on thresholds and times, and adds a `trace/get` allow-list entry whose response size and Pi cost are unmeasured. Retyping `get_automation`'s output is additive only if the new fields are optional; otherwise it's a new tool version.
**Triage:** `done`
**Outcome:** planned 2026-10-04 as phase 09: `P9-01`…`P9-05`, D-09-1…D-09-5 (owner: logic + trace steps; grammar values plus untrusted template text; two new tools; under `deny` ids masked, templates withheld). Closed `done` by `P9-05` (2026-10-06): both tools observed on the Pi, `docs/research/2026-10-06-automation-logic-on-pi.md`.

### F-54 · Logic node paths assume HA's trace path convention, unchecked · 2026-10-05
**Kind:** `unknown`
**What:** `P9-01` gives each `LogicNode` a `Path` meant to equal the trace step key `trace/get` reports (`internal/model/automation_logic.go`, `LogicNode` doc), so `P9-03` can say which condition stopped a run. The shapes were written from memory, not observed: `action/N/choose/I/conditions/J`, `action/N/default/J`, `action/N/if/condition/J`, `action/N/then/J`, `action/N/repeat/sequence/J`, and especially `action/N/parallel/I` (HA may report `parallel/I/sequence/J`) and `wait_for_trigger`/`repeat` `while`/`until` sub-paths. The only captured `trace/get` fixture is a simple automation.
**Impact:** unknown pending verification. If a shape differs, `P9-03`'s step-to-node join silently misses those steps; a fix is a path-string change in `internal/ha/automation_logic.go` plus its test.
**Triage:** `done`
**Outcome:** answered by `verify` on 2026-10-05 from Core source at `2026.9.4`, identical to `dev` (`docs/research/2026-10-05-ha-trace-paths.md`). Every shape matches HA except a bare action inside `parallel`: HA reports `…/parallel/I/sequence/0`, but the mapper says `…/parallel/I`. Filed as F-57.

### F-55 · Top-level `variables` and blueprint inputs carry logic `P9-01` does not map · 2026-10-05
**Kind:** `idea`
**What:** `MapAutomationLogic` maps only triggers/conditions/actions (the box's scope). An automation's top-level `variables`/`trigger_variables` often hold the threshold a template compares against, and a blueprint automation's config holds only `use_blueprint.input` — `P9-01` marks that case `Partial` ("blueprint automation …") rather than return empty logic (rule 7).
**Impact:** for blueprint-based automations (common for motion lights, climate) `get_automation_logic` answers partial with no nodes; for variable-driven ones it shows the template but not the value it reads. Both are typed-grammar-safe to add with the same walker.
**Triage:** `done`
**Outcome:** owner, 2026-10-05: in v1.1 (D-09-7), without reading the blueprint body. Became `P9-07`; closed `done` by it (2026-10-06).

### F-56 · `get_automation_logic` ships templates under the default `mask` profile · 2026-10-05
**Kind:** `scope`
**What:** D-09-5 withholds templates under `deny` and ships them under `allow`; it does not name `mask`, the default profile. `P9-02` follows the text literally, so under `mask` template text is returned verbatim (token-scrubbed) and may name a PRIVATE entity (`states('person.x')`) that `mask` would elsewhere tokenize (`internal/mcp/automation_logic_tools.go`, `templateTexts`).
**Impact:** on a default install, a PRIVATE id inside a template reaches the client unmasked. Withholding under `mask` too would be fail-closed but hides templated logic from default users.
**Triage:** `done`
**Outcome:** owner, 2026-10-05: withhold under `mask` too (D-09-6). Became `P9-08`; closed `done` by it (2026-10-05).

### F-57 · A bare action inside `parallel` gets the wrong trace path · 2026-10-05
**Kind:** `defect`
**What:** HA's config validation wraps a bare `parallel` branch as `{sequence: [action]}` (`_parallel_sequence_action`), and `_async_step_parallel` pushes `[idx, "sequence"]`. So the action's trace step key is `action/N/parallel/I/sequence/0`. `internal/ha/automation_logic.go` (`logicWalker.action`, `w.list(m["parallel"], p+"/parallel", …)`) maps the branch straight to `action/N/parallel/I`, and `TestMapAutomationLogic_NestedStructures_ChildrenWithTracePaths` asserts that wrong value (`service@action/3/parallel/0`). `automation/config` returns the pre-validation `raw_config`, so the payload never shows the wrapping. Branches written as `{sequence: [...]}` already map correctly. Evidence: `docs/research/2026-10-05-ha-trace-paths.md`.
**Impact:** `P9-03`'s step-to-node join silently misses every step under a bare parallel branch, so a trace can't say which of those actions ran or failed. `get_automation_logic` shows a path that matches no trace step. The fix is a path change in the walker (wrap a bare branch so its node sits at `…/parallel/I/sequence/0`) plus the corrected test. It is confined to `P9-01`'s code.
**Triage:** `done`
**Outcome:** became `P9-06`, queued ahead of `P9-03` (`plan`, 2026-10-05); closed by `P9-06`: a bare `parallel` branch maps to `…/parallel/I/sequence/0`.

### F-58 · The Observer cannot read dashboards, App/host logs or raw MQTT, so a real diagnosis stopped at its edge · 2026-12-01
**Kind:** `idea`
**What:** A live investigation (dashboard buttons disagreeing with the physical state of a light and a lamp; cleared only by restarting Home Assistant) needed Lovelace config and resources, Zigbee2MQTT logs, Core/Supervisor logs and raw MQTT messages. None are readable through the Observer, by design (gateway deny set, no broker credential), so the only offered route was SSH into the host. The restart then erased the evidence and the root cause was never established.
**Impact:** The Observer can say *what* is stale but not *why*, which is the half an engineer needs. The workaround (shell access) is strictly worse than a typed, bounded read surface. This is the reading half of a wider ask; the writing half is Phase 07 and a separate owner decision (the owner prefers to build their own write tool later).
**Triage:** `done`
**Outcome:** Written up as **Phase 10** (`phases/10-extended-read.md`). Owner answered D-10-1…D-10-3 at the 2026-12-03 `plan`. Became `P10-01`…`P10-15`; closed `done` by `P10-12` (2026-12-04): an F-58-shaped question cites dashboard config, a Zigbee2MQTT log line and an MQTT message.

### F-59 · Secret scanning does not see commit identity, so a personal email reached the public `main` · 2026-12-03
**Kind:** `defect`
**What:** Two commits on public `main` (`de02736`, 2026-12-01, and `a87dd06`, 2026-12-03, both Phase 10 planning) carried the owner's personal email as author and committer. Every earlier commit uses the GitHub `noreply` address. Cause: this clone had no local `user.email`, so git fell back to the global identity. Neither layer caught it. `githooks/pre-commit` runs `gitleaks protect --staged`, and CI's `secrets` job runs `gitleaks-action`; both scan file content, never commit metadata. Worse, `core.hooksPath` was unset in this clone, so the local hook never ran at all; only CI was scanning. The hook is opt-in per clone, and nothing notices when it is off. Anyone can read the address from `https://github.com/<owner>/<repo>/commit/<sha>.patch`, no code reading needed. Found 2026-12-03 in a leak audit; gitleaks over all 144 commits found no secret in any file.
**Impact:** Personal identity is exposed publicly. The repository's history was already rebuilt once to scrub exactly this (CLAUDE.md, secret scanning). Immediate remediation is done outside this finding: the clone's local `user.email` is now `noreply`, the two commits and PR #83's merge were recreated with identical trees, and the owner force-pushes them and asks GitHub Support to purge the old SHAs, which `refs/pull/83/head` keeps reachable. What remains open is the gap itself, which will recur in the next clone or on the next machine.
**Triage:** `done`
**Outcome:** Proposed fix, two layers like the existing gitleaks pair. (1) `githooks/pre-commit` refuses a commit whose `git var GIT_AUTHOR_IDENT` or `GIT_COMMITTER_IDENT` email is not a `users.noreply.github.com` address. It fails closed, and the check is identity-shape only, so the hook itself never names the personal address. (2) CI's `secrets` job fails a push or PR containing any commit whose author or committer email is outside the noreply set (`noreply@github.com` for web-flow merges). The owner also enables GitHub's "Block command line pushes that expose my email". (3) Something makes a missing hook visible: for example, `make check` fails when `core.hooksPath` is not `githooks`. CLAUDE.md's secret-scanning section names the new checks. **Planned 2026-12-04:** became D-10-10 and `P10-14`; closed `done` by `P10-14` (2026-12-04). The GitHub email-privacy push block stays the owner's action, outside the tree.

### F-60 · `lovelace/config` with `url_path` returned the default dashboard's bytes · 2026-12-03
**Kind:** `unknown`
**What:** `P10-02` probe: `lovelace/config` for the default dashboard and for the first `url_path` in `lovelace/dashboards/list` returned identical JSON (141304 bytes both). Either `url_path` was ignored, or both name one dashboard. Unverified which.
**Impact:** unknown pending verification — `P10-04` assumes `url_path` selects a dashboard.
**Triage:** `done`
**Outcome:** closed `done` by `verify` (2026-12-04): the probe now tries every listed `url_path`; 2 of 3 answers differ from the default (141304, 20669 and 27 bytes), so `url_path` selects a dashboard. Dashboard #1 equals the default, most likely the default's own list entry. One dashboard is strategy-only (`{strategy}`, no `views`): `P10-04`'s mapper must accept it.

### F-61 · A one-character registry name or process secret masks every standalone occurrence · 2026-12-04
**Kind:** `defect`
**What:** `P10-03`: `policy.NewTextClassifier` drops only blank names, and `redact.NewTextScrubber` drops only empty secrets (`internal/policy/text.go`, `internal/redact/text.go`). A device named `1` turns `retry 1 of 3` into `retry [masked:registry_name_…] of 3` under `mask`/`deny`. A one-character broker password `a` turns every `a` into `[redacted]` under every profile, `allow` included.
**Impact:** no leak: it fails toward hiding more. A log or dashboard text can become unreadable on an installation with a degenerate name or secret. Most likely with short device names (`TV`, `1`). A short secret is unlikely.
**Triage:** `done`
**Outcome:** re-triaged `defer` → `queue-next` at the 2026-12-04 `plan`, with F-63. The name half became D-10-9's floor (one rune, or no letter, is dropped) in `P10-13`; closes `done` when `P10-13` closes. The secret half is settled as no change: an exact-value secret must be stripped whatever its length (rule 4). closed by `P10-13` (2026-12-04): the floor landed in `policy.NewTextClassifier`; secrets deliberately have none.

### F-62 · `::` forms read as IPv6, so `std::x` and `[::]` get masked · 2026-12-04
**Kind:** `defect`
**What:** `P10-03`: the IPv6 shape accepts every form `netip.ParseAddr` does, `::` and `d::` included. Under `mask`/`deny`, `std::vector` becomes `st[masked:ipv6_…]vector` and `listening on [::]:8123` loses its `::`.
**Impact:** no leak, only over-masking. Such "addresses" name no host. Rare in HA and Zigbee2MQTT logs (Python, Node.js), which seldom print `::`.
**Triage:** `defer`
**Outcome:** re-triaged at `P10-12` (2026-12-04): stays `defer`. A 100-line Zigbee2MQTT log (stack traces, ZCL errors) held no `::` form, so the real-log trigger did not fire. A fix would mask only addresses with at least one non-zero group, plus a boundary rule for a leading word character.

### F-63 · `get_logs` masks no registry names (D-10-7) · 2026-12-04
**Kind:** `scope`
**What:** `P10-08` builds the `TextScrubber` with no `TextClassifier` names (`internal/mcp/log_tools.go`, `scrubLines`), so a person, device, entity or area name in a log line passes under `mask` and `deny`. D-10-3 and D-10-7 want them tokenized there. Building the set needs the registry readers (`Options.Inventory`, `Areas`, `States`) and a minimum-length rule (F-61).
**Impact:** under `mask`/`deny` a name the registry knows reaches the agent in log text. No secret and no address: those are scrubbed. The tool description says only registry-known names are masked, which is currently untrue.
**Triage:** `done`
**Outcome:** planned 2026-12-04: became D-10-9 and `P10-13` (builder in `internal/mcp/names.go`, floor in `policy.NewTextClassifier`, wired into `get_logs`; `P10-11` reuses it). `get_dashboard` is not wired: its model holds no free text, and templates ship only under `allow`. Closes `done` when `P10-13` closes. closed by `P10-13` (2026-12-04): `internal/mcp/names.go` builds the set per call and `get_logs` uses it; `P10-11` reuses it.

### F-64 · `NEXT.md` does not name the default and stronger models · 2026-12-04
**Kind:** `inconsistency`
**What:** `METHOD.md` §model choice says "`NEXT.md` names both models once, in project facts". `NEXT.md` has no such line. Its pointer and queue say only "stronger"/"default", so a session's model gate cannot be checked against a name. Found at `P10-09`'s gate, which passed only because the owner had just switched to the strongest model.
**Impact:** small. A session on the wrong model cannot tell from the plan. Fixing it means adding one line.
**Triage:** `done`
**Outcome:** closed `done` by the 2026-12-04 `plan`: the owner named default = Sonnet 5.5 and stronger = Opus 5.5, now one line in `NEXT.md`'s project facts.

### F-65 · `get_logs` unsupported answers fail output-schema validation · 2026-12-04
**Kind:** `defect`
**What:** `unsupportedLog` (`internal/mcp/log_tools.go`) leaves `Scrubbed` nil. The SDK's output schema types it as an object, so through the real server the call fails with `validating /properties/Scrubbed: type null, want object`. Reproduced with a log reader returning `ErrUpstreamUnavailable`. `P10-08`'s unsupported test calls `getLogs` directly, so it never saw the schema. `P10-11` hit the same thing and set `Scrubbed` to an empty map in its own `unsupportedMQTT`.
**Impact:** Supervisor absent, or an App list that cannot be read, returns a tool error instead of `unsupported` with a reason, which breaks rule 7 and DoD 6 of `P10-08` end to end. Fix is one line plus a through-the-server test.
**Triage:** `done`
**Outcome:** became `P10-15` (2026-12-04 `plan`). Closed by `P10-15` (2026-12-04): `unsupportedLog` sets `Scrubbed` to an empty map; tested through the server.

### F-66 · Broker login for the App has no ACL yet (D-10-8) · 2026-12-04
**Kind:** `scope`
**What:** `INSTALL.md` §5 tells the owner to give the App a read-only Mosquitto login with `topic read zigbee2mqtt/#`. For the `P10-12` Pi run the owner chose (2026-12-04) to create the login **without** the ACL: an `acl_file` on the Mosquitto App may deny every client not listed in it, which could cut off Home Assistant and Zigbee2MQTT. How the Mosquitto App combines its own ACL with a custom one was not verified.
**Impact:** during the run the login has the broker's default rights, so read-only rests on the binary alone (no PUBLISH encoder, D-10-4), not on a second layer. Defence in depth is missing until the ACL lands.
**Triage:** `done`
**Outcome:** the owner asked for a separate task: observe how the Mosquitto App applies a custom ACL (`verify`), then add it and update `INSTALL.md` §5 if the steps differ. Planned 2026-12-04: `P10-21` (verify, source and Pi), `P10-22` (§5 as observed), `P10-23` (observed in place). `P10-21` closed 2026-12-04: observed that the custom ACL is inert on App 7.1.3 (note `docs/research/2026-12-04-mosquitto-acl.md`). Owner chose to accept binary-only read-only (D-10-13): `P10-22` corrects `INSTALL.md` §5, `P10-23` observes. Closed `done` by `P10-23` (2026-12-04): observed on App 1.2.0, note `docs/research/2026-12-04-extended-read-on-pi.md`.

### F-67 · `get_mqtt_messages` live window can exceed the call's own deadline · 2026-12-04
**Kind:** `defect`
**What:** `get_mqtt_messages` is `ClassNormalRead` (`internal/mcp/catalog.go:99`), whose deadline is 10 s (`internal/policy/budget.go:76`). The call first reads the device list over one broker connection, then listens for `listen_seconds` (accepted up to `MaxMQTTListenSeconds`, 60) over a second one. On the Pi (`1.2.0-rc1`, `mask`) a call with a 10 s window returned `ha: caller deadline exceeded: mqtt read` (`callerError`, `internal/mqtt/client.go:398`). By reading the code, any window of about 9 s or more cannot finish inside the deadline. Not yet reproduced with a short window or `listen_seconds: 0`.
**Impact:** a live listen above roughly 9 s returns an error instead of the messages gathered so far, and the tool advertises up to 60 s. Retained-only reads (`listen_seconds: 0`) are unaffected as far as the code shows.
**Triage:** `done`
**Outcome:** reproduced on the Pi (window 8 s ok in 8.0–8.5 s; window 10 s `caller deadline exceeded` at 10,002 ms). Owner chose a 30 s window with the tool's own class (2026-12-04): `ClassLiveRead`, 40 s deadline, `MaxListen` 30 s, HTTP write timeout from `LongestDeadline()`. Closed by `P10-12`; numbers in `docs/research/2026-12-04-extended-read-on-pi.md`.

### F-68 · `get_dashboard` returns `entities: null` for many `custom:button-card` cards · 2026-12-04
**Kind:** `defect`
**What:** On the Pi's default dashboard (`1.2.0-rc1`, all three profiles) several `custom:button-card` entries come back with `Entities: null` and no children, next to others that carry one entity. The entity is probably set through a template or a nested key the mapper does not read. By observation only; the card config was not inspected.
**Impact:** a card naming a stale or removed entity through that route is invisible to the tool, which is its stated purpose. `null` reads as "names none", not "could not map".
**Triage:** `done`
**Outcome:** planned 2026-12-04: `P10-19` (verify the card shapes), `P10-20` (mapper: resolve template-inherited entities, mark unresolved, `[]` not `null`), `P10-23` (observed on the Pi). Closes when `P10-23` closes. Re-planned 2026-12-04 (`plan`, D-10-14) after `P10-19`: `P10-20` reads entity keys wherever a card names one, `P10-24` adds the `Unresolved` marker and `[]`; closes with `P10-23`. Closed `done` by `P10-23` (2026-12-04): observed on App 1.2.0, note `docs/research/2026-12-04-extended-read-on-pi.md`.

### F-69 · Zigbee2MQTT names containing `/` cannot be read by `get_mqtt_messages` · 2026-12-04
**Kind:** `scope`
**What:** a friendly name with `/` is `unsupported` before any subscription (by design: it would build a topic with an extra level). Zigbee2MQTT allows such names, and at least one device on the Pi carries one. The call costs 0 ms and is audited as a success.
**Impact:** those devices have no MQTT evidence through this tool; users will hit it. No leak.
**Triage:** `done`
**Outcome:** planned 2026-12-04: `P10-16` (verify Zigbee2MQTT's name rules and base topics), `P10-17` (🧠 review, D-10-12: widen or keep with a plain reason), `P10-18` (implement), `P10-23` (observed on the Pi). Closes when `P10-23` closes. `P10-17` (2026-12-04) decided D-10-12: widen, with reserved-level and overlap rules; residual filed as F-73 (`defer`). Closed `done` by `P10-23` (2026-12-04): observed on App 1.2.0, note `docs/research/2026-12-04-extended-read-on-pi.md`.

### F-70 · The text scrubber masks a protocol key that equals a registry name (`linkquality`) · 2026-12-04
**Kind:** `inconsistency`
**What:** under `mask` and `deny`, a message's JSON key `linkquality` came back as `[masked:registry_name_…]` on every message, because the registry holds a name equal to it. Under `allow` the key is intact.
**Impact:** over-masking only, no leak; a diagnostic reader loses a field name it needs.
**Triage:** `defer`
**Outcome:** re-triage if more keys are hit. A fix would skip masking when the match is a JSON object key.

### F-71 · Log text mixes UTC and local time with no zone marker · 2026-12-04
**Kind:** `inconsistency`
**What:** App lines carry UTC, Zigbee2MQTT lines carry the local time, and `get_logs` returns both as written. An agent misread the offset twice in the P10-12 session.
**Impact:** wrong ordering of events across sources. The tool does not guess, by rule 7.
**Triage:** `defer`
**Outcome:** a one-line statement in the tool description, or a field naming the source's zone, if it keeps biting.

### F-72 · The audit line writes request parameters (device names, entity ids) in clear · 2026-12-04
**Kind:** `idea`
**What:** `{"msg":"audit","tool":"get_mqtt_messages","parameters":{"device":"…"}}`: the App log carries the ids a caller asked about, under every profile. No token is involved (rule 4 holds).
**Impact:** real ids sit in a log users paste into chats and issues, which the secret-scanning rule treats as a leak path.
**Triage:** `defer`
**Outcome:** the owner decides whether parameters belong in the audit under `mask`/`deny`.

### F-73 · A Zigbee2MQTT group named after a leading part of a device name can collide with that device's topics · 2026-12-04
**Kind:** `defect`
**What:** D-10-12 rule 4 refuses a device name `a/b` when a *device* named `a` is listed, because anything under `<base>/a/` is treated as `a`'s. Group names are not visible: they live in `bridge/groups`, outside `P10-01`'s three-filter set. A group named `a` therefore passes, and a read for device `a/b` could receive group traffic published under `<base>/a/…` on `<base>/a/b`. The `/availability` form is already closed by name (D-10-12 rule 3).
**Impact:** misattributed, already-scrubbed traffic from under `<base>/`, needing a group named after a leading part of a device name. No write, nothing read outside the ACL. Closing it needs a fourth filter (`<base>/bridge/groups`) and a new review.
**Triage:** `defer`
**Outcome:** accepted residual in D-10-12 (`P10-17`). Re-triage if a misattributed read is observed, or if `bridge/groups` enters the filter set for another reason.

### F-74 · The dashboard mapper does not walk `tap_action`, so popup cards are never mapped · 2026-12-04
**Kind:** `scope`
**What:** `internal/ha/lovelace/map.go` reads only `entity`, `entities`, `card` and `cards`. On the Pi's YAML-mode default dashboard, 33 `custom:button-card` lines sit in 16 popup files loaded with `!include` under `tap_action` (`docs/research/2026-12-04-button-card-shapes.md`). Whether Core's WebSocket config carries them expanded was inferred, not observed.
**Impact:** entities named only inside popups are invisible to `get_dashboard`, which is its stated purpose; no marker says so.
**Triage:** `done`
**Outcome:** re-planned 2026-12-04 (`plan`, D-10-14 rule 2): `card`/`cards` found anywhere in a card's keys are walked as children; `!include` arrives expanded (observed indirectly in `P10-04`). Became `P10-20`; `P10-23` counts the popup cards against the note's 33. Closes with `P10-23`. Closed `done` by `P10-23` (2026-12-04): observed on App 1.2.0, note `docs/research/2026-12-04-extended-read-on-pi.md`.

### F-75 · `P10-20`'s draft DoD targets a class the owner's dashboard does not have · 2026-12-04
**Kind:** `inconsistency`
**What:** `P10-19` observed 0 cards inheriting an entity from a template. The six cards without `entity` name entities in `triggers_update` (3), in `states['…']` literals inside `variables` (1), or none (2). `P10-20` item 1 resolves template-inherited entities and says to stop when the note shows an uncovered class.
**Impact:** building `P10-20` as drafted changes nothing on the install that raised F-68.
**Triage:** `done`
**Outcome:** `plan` (2026-12-04) superseded the draft with D-10-14: `P10-20` (entity keys incl. `triggers_update`, popups) and `P10-24` (marker, `[]`); template inheritance rejected, nothing observed to resolve. Closes with `P10-23`. Closed `done` by `P10-23` (2026-12-04): observed on App 1.2.0, note `docs/research/2026-12-04-extended-read-on-pi.md`.

### F-76 · D-10-6 calls `[[[ … ]]]` a template, but the mapper counts it as free text · 2026-12-04
**Kind:** `inconsistency`
**What:** D-10-6 (phase 10 Decisions) routes Jinja and button-card `[[[ … ]]]` strings to `untrusted_template` under `allow`. `walker.text` (`internal/ha/lovelace/map.go`) recognises only `{{` / `{%`, so a JavaScript template is counted in `Withheld`. `P10-04`'s DoD said "template strings", not which kinds. `P10-20`'s superseded draft said JavaScript text never ships, which contradicted D-10-6.
**Impact:** under `allow`, the reader cannot see the JavaScript that decides which entities a button-card shows. No leak: the drift withholds more than the decision allows, not less.
**Triage:** `done`
**Outcome:** D-10-14 rule 4 restates D-10-6. Became `P10-24` (2026-12-04 `plan`); closed by `P10-24` (2026-12-04): `[[[ ]]]` goes to `Templates`.

### F-77 · Named YAML-mode dashboards are refused while the YAML-mode default is served · 2026-12-04
**Kind:** `inconsistency`
**What:** `Reader.checkReadable` (`internal/ha/lovelace/reader.go`) answers `ErrUnsupported` for a named dashboard whose mode is not `storage`, with the reason "its config is a file this server does not read". The default dashboard skips that check. On the Pi it is in YAML mode, and Core serves it through the same `lovelace/config` command, already parsed (`P10-12`, `P10-19`). Reading Core's source suggests that a named YAML dashboard is served the same way. That was not observed.
**Impact:** an install with a YAML-mode named dashboard gets `unsupported` for it, with a reason that misleads: Core reads the file, this server never does. Rule 7 holds, because nothing is fabricated. This is not seen on the owner's install, whose named dashboard is in UI mode.
**Triage:** `defer`
**Outcome:** re-triage if a YAML-mode named dashboard is wanted. Run `verify` first, to see that `lovelace/config` with its `url_path` serves it.

### F-78 · A view's badges name entities the mapper does not read · 2026-12-04
**Kind:** `scope`
**What:** `walker.view` scans every key other than `path`, `type`, `cards` and `sections` as text. A view's `badges` (`[{type: entity, entity: a.x}]` or bare ids) therefore count in `Withheld`, and no entity id comes out of them. D-10-14 covers card keys only.
**Impact:** an entity named only in a view badge does not appear in `get_dashboard`, so a stale badge is not visible. The size is unknown: the owner's dashboards were not counted for badges.
**Triage:** `defer`
**Outcome:** re-triage if `P10-23` or a user shows a stale badge. A fix gives `DashboardView` its own `Entities`.
