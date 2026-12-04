# Next

<!-- BOUNDED FILE — rewritten in place, never appended to. Keep under ~100 lines.
     Anything that grows goes to journal/. This file is read by every session. -->

**▶ Active:** `P10-20` · Lovelace mapper: entities wherever a card names one, popups as children (D-10-14) — phase file `docs/development/phases/10-extended-read.md` · default model (Sonnet 5.5) · no flags.
**Models:** default **Sonnet 5.5** (`claude-sonnet-5-5`) · stronger **Opus 5.5** (`claude-opus-5-5`), for 🧠 boxes and `plan` sessions. Owner, 2026-12-04 (F-64).
v1.0 is cut in the tree; the owner tags `v1.0.0` and pushes. v1.1 is set to `1.1.0` in the tree: the owner merges, tags `v1.1.0` and pushes, which rebuilds the final image. v1.2 is set to `1.2.0` in the tree (`P10-12`): the owner reviews, merges, tags `v1.2.0` and pushes.

> Advancing this pointer is part of finishing a task, together with ticking the
> box, recomputing status and appending a journal entry. All four, or none.

## Suspended

None.

## Queue

Ordered by dependency, not by phase number. Work strictly top to bottom, one per
cycle. Remove a row when its task closes.

| # | id | task | phase | model | flags |
|--:|----|------|-------|-------|-------|
| 1 | `P10-20` | Lovelace mapper: entity keys anywhere in a card, popups as children (D-10-14 rules 1–2) | 10 | Sonnet 5.5 | — |
| 2 | `P10-24` | Lovelace: `Unresolved` marker, `[[[ ]]]` as template, `Entities: []` (D-10-14 rules 3–5) | 10 | Sonnet 5.5 | `blocked:P10-20` |
| 3 | `P10-22` | `INSTALL.md` §5: no ACL, and why (D-10-13, F-66) | 10 | Sonnet 5.5 | — |
| 4 | `P10-23` | Observe on the Pi and set the version | 10 | Sonnet 5.5 | `live-verify` `blocked:P10-20,P10-22,P10-24` |

**Ordering rationale (2026-12-04, `plan` for F-74/F-75).** D-10-14 replaced `P10-20`'s draft: `P10-19` observed no template-inherited
entities. `P10-20` comes before `P10-24` because the marker is computed over the keys `P10-20` teaches the walker to
read. `P10-22` has no dependency, so it sits anywhere before `P10-23`. `P10-23` stays last, so that one deploy
observes every fix. `defer`s re-triaged: all twelve unchanged, no trigger fired. New: F-76 (`queue-next` → `P10-24`),
F-77 and F-78 (`defer`). Drift repaired: D-10-11 and D-10-13 had landed under Tasks and were moved back into
Decisions.

**Earlier rationale (2026-12-04, `plan` for F-66/F-68/F-69).** Each finding rests on a fact nobody has observed, so
each chain opens with a verify box. F-69's chain goes first: it needs no owner time, and its review (`P10-17`) is the
only 🧠 box. `P10-19` and `P10-21` sit side by side so that one sitting at the Pi serves both. The boxes that follow
them build only on what those notes show. `P10-23` is last: one deploy observes all three fixes. `defer`s re-triaged,
all eleven unchanged: no trigger fired. F-72 waits on an owner answer (audit parameters under `mask`/`deny`).

**Earlier rationale (2026-12-04, `plan` for F-65).** `P10-15` before `P10-12`: the Pi run must see `get_logs` answer
`unsupported` rather than a schema error, and the fix is one line plus a through-the-server test. Scope is `get_logs` only:
the other map-typed outputs were checked and already return `{}`. `defer`s re-triaged, all eight unchanged: no trigger
fired (F-62's is `P10-12` itself).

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

**Open decision:** none. D-10-14 (2026-12-04 `plan`): a card's entities are read from `entity`/`entity_id`/`entities`/`triggers_update` anywhere in its keys, `card`/`cards` there are children, unresolved templates are marked (`javascript`/`jinja`/`template_ref`) rather than mined, `[[[ ]]]` follows D-10-6 — owner may overturn at review. D-10-13 (owner, 2026-12-04 `P10-21`): read-only rests on the encoder alone, the Mosquitto App's ACL being inert; `INSTALL.md` §5 says so. D-10-12 (2026-12-04 `P10-17`): a device name with `/` is read, unless a level is empty or reserved (`bridge` first, `set`/`get` later, `availability` last) or another listed device is named after a leading part of it; group collisions accepted as F-73 — owner may overturn at review. D-10-11 (owner, 2026-12-04 `P10-12`): a live MQTT window may last 30 s in its own `live_read` class with a 40 s deadline. D-10-9, D-10-10 (2026-12-04 `plan`): the name set is built per request from the cached readers, has a floor in the classifier and fails closed under `mask`/`deny`; commit identity must be noreply, checked in the hook, in CI and by `make check` — owner may overturn at review. D-10-1…D-10-3 (owner, 2026-12-03 `plan` for F-58): the Observer reads all four sources itself;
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
| 10 | Extended Read (Dashboards, Logs, MQTT) — gate opened | 34 / 38 |

Counts include each phase's decision entries, which are boxes too. Phase 08's
ticks are D-08-1…D-08-20, P8-01, P8-02, P8-03, P8-04, P8-05, P8-07, P8-08, P8-09, P8-10, P8-11, P8-12, P8-13, P8-14, P8-15, P8-16, P8-17, P8-18, P8-06 and P8-19.

Phases 00–04 are milestone M1 (v1 observer); phase 05 (M2) is complete. Phase 08
ships them as v1.0 and runs before 06–07, which stay gated: they open only on an
explicit owner decision plus a fresh security review, and need v1 usage data. Phase 09
(automation logic, F-53) is v1.1, read-only, and not gated: it adds two read tools, no write path.
Phase 10 (extended read, F-58) widens the read surface: the owner answered D-10-1…D-10-3 on 2026-12-03; the
security review half of its gate closed with `P10-01` (ADR-014, §4 T11–T16); code lands only within its allow/deny table.

Last refreshed: 2026-12-04 (`plan` for F-74/F-75)

## Open findings

<!-- DERIVED from FINDINGS.md — counts only, never the findings themselves.
     grep -c '^\*\*Triage:\*\* `queue-next`' docs/development/FINDINGS.md  (etc.)
     This block exists so captured work cannot quietly rot: every session sees it. -->

`blocks-active` 0 · `queue-next` 6 · `defer` 14 · `unknown` 0 (open)

> Any `blocks-active` is stop-work. If `queue-next` is non-zero and the queue
> above has fewer than 3 rows, drain it with `devflow plan` before continuing —
> a queue that empties while findings wait is how real work gets lost.
>
> An open `unknown` outranks the queue: it is an assumption the plan already
> rests on. Run `devflow verify` before building further on it.

**F-65** closed `done` by `P10-15` (2026-12-04). **F-64** closed `done` by `plan` (2026-12-04): models named above. **F-63** and **F-61** closed `done` by `P10-13` (2026-12-04). **F-60** closed `done` by `verify` (2026-12-04): `url_path` selects a dashboard. **F-59** closed `done` by `P10-14` (D-10-10); GitHub's email push block stays the owner's action. **F-58** closed `done` by `P10-12` (2026-12-04). **F-67** closed `done` by `P10-12` (D-10-11). `queue-next`, all planned 2026-12-04: **F-66** (broker ACL → `P10-21`, `P10-22`), **F-68** (`custom:button-card` `entities: null` → `P10-19` done, `P10-20`, `P10-24`), **F-74** (popups under `tap_action` not mapped) and **F-75** (`P10-20`'s draft misses the observed classes), both → `P10-20`/`P10-24` (D-10-14), **F-76** (`[[[ ]]]` counted as text against D-10-6 → `P10-24`), **F-69** (names with `/` → `P10-16`…`P10-18`); each closes with `P10-23`, except F-76, which closes with `P10-24`. **F-53** closed `done` by `P9-05`. **F-57** closed `done` by `P9-06`. **F-56** closed `done` by `P9-08`. **F-55** closed `done` by `P9-07` (D-09-7). **F-54** closed `done` by `verify` (2026-10-05): every other path shape matches Core 2026.9.4. **F-51** closed `done` by `P8-19`. No `blocks-active` (**F-45** closed `done` by `P8-13`, 2026-10-04). **F-46** closed `done` by `P8-16`. **F-47** closed `done` by `P8-17`. **F-50** closed `done` by `P8-18`; **F-49** closed `done` by `P8-14`. Fourteen `defer`s: **F-77** (named YAML-mode dashboards refused while the default is served), **F-78** (view badges' entities not read), **F-73** (a Zigbee2MQTT group named after a leading part of a device name; D-10-12's accepted residual), **F-70** (`linkquality` masked as a registry name), **F-71** (log time without zone), **F-72** (audit parameters in clear), **F-62** (`::` forms masked as IPv6; re-triaged at `P10-12`, stays), **F-52** (no LICENSE; owner deferred 2026-10-04), **F-32** (D-05-7's
`search/related` fallback), **F-33** (phase 06 topic), **F-34** (non-admin gets
no automation hypotheses), **F-36** (statistics-based staleness; re-triage on v1
usage data), **F-43** (TLS; re-triage with remote access), **F-44** (configurable budget limits; v1 usage data). No open `unknown` (**F-54** `verify`d 2026-10-05, **F-48** 2026-10-04, both closed `done`).

## Recent

Last 5 closed tasks, one line each. Older entries live in `journal/`.

- 2026-12-04 · `P10-21` — source + Pi: the Mosquitto App's nginx answers `/superuser` and `/acl` 200, so a custom `acl_file` is never reached; `ha_inspector` read and wrote outside its ACL; note `docs/research/2026-12-04-mosquitto-acl.md`; F-66's layer does not exist; owner chose D-10-13 (accept), `P10-22` rewritten.
- 2026-12-04 · `P10-19` — read the owner's YAML-mode dashboard by masked `grep`: 38 button-cards, 32 plain, 6 with no `entity` (3 name ids in `triggers_update`, 1 in JS, 2 none), 0 template-inherited; note `docs/research/2026-12-04-button-card-shapes.md`; F-74, F-75 filed.
- 2026-12-04 · `P10-18` — `get_mqtt_messages` applies D-10-12: `mqtt.ValidateDeviceName` (one copy, two callers), overlap check in `deviceListed`, per-rule reasons without the name.
- 2026-12-04 · `P10-17` — D-10-12: widen `/` names, refusing empty and reserved levels (`bridge`, `set`/`get`, `availability`) and overlap with another listed device; grammar and §4 amended, `P10-18` DoD rewritten; F-73 `defer`.
- 2026-12-04 · `P10-16` — read Zigbee2MQTT 2.14.4 source: validation refuses no reserved words (`bridge/…`, `x/set` accepted), a `/` makes topic levels, `bridge/info` strips three credentials; note `docs/research/2026-12-04-z2m-friendly-names.md`.
