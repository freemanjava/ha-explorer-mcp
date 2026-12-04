# Next

<!-- BOUNDED FILE — rewritten in place, never appended to. Keep under ~100 lines.
     Anything that grows goes to journal/. This file is read by every session. -->

**▶ Active:** `P10-12` · Observe on the Pi, measure, ship v1.2 — `phases/10-extended-read.md` · default model (Sonnet 5.5) · `live-verify`. Last task of phase 10.
**Models:** default **Sonnet 5.5** (`claude-sonnet-5-5`) · stronger **Opus 5.5** (`claude-opus-5-5`), for 🧠 boxes and `plan` sessions. Owner, 2026-12-04 (F-64).
v1.0 is cut in the tree; the owner tags `v1.0.0` and pushes. v1.1 is set to `1.1.0` in the tree: the owner merges, tags `v1.1.0` and pushes, which rebuilds the final image.

> Advancing this pointer is part of finishing a task, together with ticking the
> box, recomputing status and appending a journal entry. All four, or none.

## Suspended

**`P10-12`** (2026-12-04), in progress, not closed. Done: `1.2.0-rc1` is on `main` (merged by accident via PR #98) and its images are in GHCR; it runs on the Pi (rating 7, `manager`, AppArmor on, `mask`, MQTT configured without an ACL, F-66); first observations under `mask` taken. Remains: confirm F-67, then per-tool/per-profile measurements (`mask`, `allow`, `deny`), the research note, caps and classes, F-62 re-triage, version `1.2.0`. Waits on: nothing blocking; **F-67** (`queue-next`) is decided inside this task. Full state and the call plan: `docs/research/2026-12-04-p10-12-pi-run-handoff.md`.

## Queue

Ordered by dependency, not by phase number. Work strictly top to bottom, one per
cycle. Remove a row when its task closes.

| # | id | task | phase | model | flags |
|--:|----|------|-------|-------|-------|
| 1 | `P10-12` | Observe on the Pi, measure, ship v1.2 | 10 | default | `live-verify` |

**Ordering rationale (2026-12-04, `plan` for F-65).** `P10-15` before `P10-12`: the Pi run must see `get_logs` answer
`unsupported` rather than a schema error, and the fix is one line plus a through-the-server test. Scope is `get_logs` only:
the other map-typed outputs were checked and already return `{}`. `defer`s re-triaged, all eight unchanged: no trigger
fired (F-62's is `P10-12` itself).

**Earlier rationale (2026-12-04, `plan` for F-59/F-61/F-63/F-64).** `P10-13` first: `get_logs` ships a description
claiming name masking that does not happen, and `P10-11` then reuses the builder instead of retrofitting it. `P10-14`
next: cheap, and it guards every commit after it. Then `P10-11`; `P10-12` stays last and observes all three tools with
names masked. `defer`s re-triaged: F-61 → `queue-next` (into `P10-13`); the other eight unchanged, since no trigger fired.

**Earlier rationale (2026-12-03, `plan` for F-58).** `P10-01` first: the security review is half of the phase gate and
fixes the exact allow/deny lists the code boxes implement. `P10-02` before any reader: every mapper rests on shapes nobody
has observed. `P10-03` is shared by all three tools and needs no facts. Then dashboards end to end (no new permission),
logs (the `manager` role), MQTT last (new credential and new protocol code). `P10-12` last: one Pi deploy observes all
three. `defer`s re-triaged, unchanged: no trigger fired (F-43 is re-triaged inside `P10-01`).

**Phase 10's allow/deny lists** (`P10-01`, 2026-12-03) live in its phase file's Design Notes; `P10-04`, `P10-06`
and `P10-09` implement them verbatim. F-43 re-triaged there: stays `defer`.

**Phase 05's design decisions** (D-05-1…10) stand in its phase file: separate
fact/inference/recommendation types, one `ConfidenceFor`, overlap-with-tolerance
clusters, no health score, flat mesh analyzer, `analyze_automation_health` as
the twenty-first tool, mapper-side dependencies, budget classes as measured.

**Earlier decisions, still standing.** *Transport:* stdio only (phase 01) — **superseded in part by D-08-1**
(HTTP in the App, LAN, port closed by default, owner-set secret, fail closed; stdio kept for development).
*HTTP transport security:* D-08-4…D-08-11 / ADR-013 (`P8-08`) — bearer secret with constant-time compare and
`Authorization` stripped before the SDK; any `Origin` refused; `:8790` `POST /mcp`; 128 KiB body, 4 in flight;
stateless JSON; transport by env fixed in `run.sh`, secret from `/data/options.json`; no TLS in v1.
*Supervisor:* `hassio_api: true` at the default role (phase 00) — **superseded by D-10-2**: `hassio_role: manager` since `P10-06`, with the gateway allow-list as the only Supervisor-side lock. *Catalog:* the
full twenty before release (phase 03). *HA versions:* current release only
(phase 00). `P4-05`: a PRIVATE entity is excluded outright from both `find_*`
tools under the deny profile, never masked.

**Open decision:** none. D-10-9, D-10-10 (2026-12-04 `plan`): the name set is built per request from the cached readers, has a floor in the classifier and fails closed under `mask`/`deny`; commit identity must be noreply, checked in the hook, in CI and by `make check` — owner may overturn at review. D-10-1…D-10-3 (owner, 2026-12-03 `plan` for F-58): the Observer reads all four sources itself;
`hassio_role: manager`; redaction is profile-only as D-09, no per-request opt-in. D-10-4…D-10-8 (2026-12-03 `plan`): three
tools, hand-rolled MQTT subscriber with no PUBLISH encoder, dashboards mapped not verbatim, registry-known names, broker
credential from App options only — owner may overturn at review. D-09-6, D-09-7 (owner, 2026-10-05 `plan`): templates ship only under `allow` (F-56); v1.1 maps `variables`, `trigger_variables` and blueprint inputs, not the blueprint body (F-55). D-09-1…D-09-5 (owner, 2026-10-04 `plan` for F-53): logic + trace steps; grammar values plus raw template text marked untrusted (a knowing widening of rule 6/T2); two new tools; under `deny` PRIVATE ids masked and templates withheld. D-08-20 (owner, 2026-10-04 `plan`): root README is a short landing page; licensing deferred (F-52). D-08-19 (2026-10-04 `plan`): a tool's `IsError` result is classified and redacted from `GetError()` like a returned error — owner may overturn at review. D-08-16…D-08-18 (2026-10-04 `plan`): requests counted at the wire seams through a context meter, `result_bytes` measured from the result, traces keyed by config id — owner may overturn at review. D-08-13…D-08-15 (2026-10-04 `plan`): Supervisor envelope unwrapped in `get`, mappers require their key, uncalled Supervisor routes dropped — owner may overturn at review. D-08-12 (owner, 2026-10-03): App options = privacy profile + log level; budget
limits stay constants, CLAUDE.md corrected in `P8-12`. D-08-1 decided 2026-10-03 (evidence: `docs/research/2026-10-03-mcp-client-paths.md`). Q10 (persistence) closed
2026-10-03: memory-only in v1.

**Probes:** `cmd/spike` / `cmd/measure` take `HA_URL` + `HA_TOKEN` and report
shapes and costs only; the owner runs them and pastes the report — no HA token
reaches the agent (owner's choice, 2026-08-23).

## Status

<!-- DERIVED — do not hand-edit. Regenerate:
for f in docs/development/phases/*.md; do
  printf '%s %s/%s\n' "$(basename "$f")" \
    "$(grep -c '^- \[x\]' "$f")" "$(grep -c '^- \[[ x]\]' "$f")"
done
-->

| phase | theme | done / total |
|------:|-------|:------------:|
| 00 | Spike & Foundations | 15 / 15 |
| 01 | HA Access & Read-Only Gateway | 10 / 10 |
| 02 | Policy, Privacy, Budget & Audit | 8 / 8 |
| 03 | MCP Server & Inventory Tools | 11 / 11 |
| 04 | History, Statistics & Detection | 6 / 6 |
| 05 | Diagnostics & Evidence Engine | 26 / 26 |
| 06 | Proposal Mode — gated | 0 / 1 |
| 07 | Controlled Change (Admin) — gated | 0 / 1 |
| 08 | v1.0 Release | 39 / 39 |
| 09 | Automation Logic & Trace Steps | 15 / 15 |
| 10 | Extended Read (Dashboards, Logs, MQTT) — gate opened | 24 / 25 |

Counts include each phase's decision entries, which are boxes too. Phase 08's
ticks are D-08-1…D-08-20, P8-01, P8-02, P8-03, P8-04, P8-05, P8-07, P8-08, P8-09, P8-10, P8-11, P8-12, P8-13, P8-14, P8-15, P8-16, P8-17, P8-18, P8-06 and P8-19.

Phases 00–04 are milestone M1 (v1 observer); phase 05 (M2) is complete. Phase 08
ships them as v1.0 and runs before 06–07, which stay gated: they open only on an
explicit owner decision plus a fresh security review, and need v1 usage data. Phase 09
(automation logic, F-53) is v1.1, read-only, and not gated: it adds two read tools, no write path.
Phase 10 (extended read, F-58) widens the read surface: the owner answered D-10-1…D-10-3 on 2026-12-03; the
security review half of its gate closed with `P10-01` (ADR-014, §4 T11–T16); code lands only within its allow/deny table.

Last refreshed: 2026-12-04 (`P10-15`)

## Open findings

<!-- DERIVED from FINDINGS.md — counts only, never the findings themselves.
     grep -c '^\*\*Triage:\*\* `queue-next`' docs/development/FINDINGS.md  (etc.)
     This block exists so captured work cannot quietly rot: every session sees it. -->

`blocks-active` 0 · `queue-next` 3 · `defer` 8 · `unknown` 0 (open)

> Any `blocks-active` is stop-work. If `queue-next` is non-zero and the queue
> above has fewer than 3 rows, drain it with `devflow plan` before continuing —
> a queue that empties while findings wait is how real work gets lost.
>
> An open `unknown` outranks the queue: it is an assumption the plan already
> rests on. Run `devflow verify` before building further on it.

**F-65** closed `done` by `P10-15` (2026-12-04). **F-64** closed `done` by `plan` (2026-12-04): models named above. **F-63** and **F-61** closed `done` by `P10-13` (2026-12-04). **F-60** closed `done` by `verify` (2026-12-04): `url_path` selects a dashboard. **F-59** closed `done` by `P10-14` (D-10-10); GitHub's email push block stays the owner's action. **F-58** `queue-next`: became `P10-01`…`P10-12`, closes with `P10-12`. **F-53** closed `done` by `P9-05`. **F-57** closed `done` by `P9-06`. **F-56** closed `done` by `P9-08`. **F-55** closed `done` by `P9-07` (D-09-7). **F-54** closed `done` by `verify` (2026-10-05): every other path shape matches Core 2026.9.4. **F-51** closed `done` by `P8-19`. No `blocks-active` (**F-45** closed `done` by `P8-13`, 2026-10-04). **F-46** closed `done` by `P8-16`. **F-47** closed `done` by `P8-17`. **F-50** closed `done` by `P8-18`; **F-49** closed `done` by `P8-14`. Eight `defer`s: **F-62** (`::` forms masked as IPv6; re-triage at `P10-12`), **F-52** (no LICENSE; owner deferred 2026-10-04), **F-32** (D-05-7's
`search/related` fallback), **F-33** (phase 06 topic), **F-34** (non-admin gets
no automation hypotheses), **F-36** (statistics-based staleness; re-triage on v1
usage data), **F-43** (TLS; re-triage with remote access), **F-44** (configurable budget limits; v1 usage data). No open `unknown` (**F-54** `verify`d 2026-10-05, **F-48** 2026-10-04, both closed `done`).

## Recent

Last 5 closed tasks, one line each. Older entries live in `journal/`.

- 2026-12-04 · `P10-15` — `unsupportedLog` returns `Scrubbed: {}` so unsupported `get_logs` answers pass the output schema; tested through the in-memory server, refusal and unknown slug stay errors.
- 2026-12-04 · `P10-11` — `get_mqtt_messages` (26th tool): name checked against retained `bridge/devices`, payloads scrubbed with the registry name set into `untrusted_text`, topic never returned; `Options.MQTT`/`MQTTDisabledReason` wired in `cmd/server`.
- 2026-12-04 · `P10-14` — `githooks/check-identity` (pending / range / email) with shell test in `make check`; pre-commit and CI `identity` job call it; `make check` fails without `core.hooksPath=githooks` unless `CI`.
- 2026-12-04 · `P10-13` — registry name set built per call in `internal/mcp/names.go`, floor in the classifier, wired into `get_logs`; unreadable registry fails the call under `mask`/`deny`.
- 2026-12-04 · `P10-10` — `mqtt_*` App options (optional, password masked), `loadMQTT` disables without a host and refuses a wildcard base; password redacted from logs; INSTALL §5.
