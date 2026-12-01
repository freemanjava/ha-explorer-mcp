# Phase 10 — Extended Read (Dashboards, Logs, Raw MQTT)

**Milestone:** post-v1.1 (extends the Observer; independent of Phases 06–07) · **Target version:** v1.2

> ⚠️ **Gated phase. Do not start on the strength of this file.** It widens what the
> Observer can read, and every source below is one the gateway deny set currently
> refuses or the App has no credential for. Opening it is an explicit owner decision
> plus a fresh security review of the new read surface. It needs nothing from
> Phase 07 and must not be built on a write path.

## Origin

Finding **F-58** (2026-12-01). A real investigation, dashboard buttons disagreeing
with the physical state of a light and a lamp, stopped at the Observer's edge.
Diagnosis needed four things the Observer cannot read, and the only offered
alternative was SSH into the host, which is the wrong answer: it hands an assistant
a shell to get four read-only views. The restart that "fixed" it erased the evidence,
so the root cause was never established.

## Goal

An agent can read, **read-only and bounded**, the places an engineer would otherwise
open a shell for:

| Source | Why it was needed | Candidate read path |
|---|---|---|
| Dashboard (Lovelace) config and resource list | Inspect button-card state templates; see stale `/hacsfiles/...` resource URLs | HA WebSocket `lovelace/config`, `lovelace/resources` |
| Zigbee2MQTT and other App logs | Find why state reports from a device stopped for hours while it stayed "available" | Supervisor logs endpoint, per App |
| Core / Supervisor / host logs | Correlate errors around a restart | Supervisor logs endpoints |
| Raw MQTT messages | Decide whether a device never published or HA missed the message | Read-only subscription, own broker user |

The goal is read access to *evidence*, shaped as engineer tasks (ADR-007), not a
route or a shell.

## Depends On

The v1 Observer (Phases 01–05, 08) and Phase 09's automation-logic reader as the
precedent for returning user-authored config under the privacy profile. **Not**
Phase 06 or 07.

## Add Under

```text
internal/ha/lovelace/    # typed reader for dashboard config and resources
internal/ha/logs/        # bounded log reader behind the Supervisor permission decision
internal/mqtt/           # read-only subscriber, topic allow-list, own credentials
internal/mcp/            # dashboard_tools.go, log_tools.go, mqtt_tools.go
```

## Design Notes

- **No tool accepts a route, command, path, topic pattern, query or code.** A log tool
  takes an App slug from a closed set and a time window; an MQTT tool takes a device
  friendly name and a bounded duration. The topic is constructed server-side.
- **The deny set stays in front.** `supervisor/api` remains refused by name. Logs go
  through a purpose-built typed reader, not by loosening that entry, and the new reader
  is covered by the same single-chokepoint test as F-18.
- **Privacy is the hard part, not transport.** Dashboard YAML and logs contain names,
  addresses, device identifiers and sometimes secrets. Responses pass through the
  existing redaction pipeline *and* a log-specific scrubber (tokens, passwords,
  addresses, personal names), honour the privacy profile as `get_automation_logic`
  does (D-09-5, D-09-6), and carry the `PrivateExcluded` count like other tools.
- **Everything is bounded.** Time window, line count and bytes per call; truncation is
  marked, never silent. An unavailable source returns `unsupported` with a reason, not
  an empty result (doc §18).
- **MQTT needs its own credential**: a broker user with `read` only on
  `zigbee2mqtt/#`, stored in App options, never reusing an existing admin login. A
  retained-message read is preferred to a live subscription; a live window is a
  separate, budgeted call.
- **Evidence order, not guesswork.** The log tool exists so a restart is not the only
  tool: operators should read the stale window *before* restarting HA, which destroys
  it. Documentation for these tools says so.
- **Not a shell, not SSH.** No path in this phase executes anything on the host.

## Tasks

*Not planned.* See the gate above. Tasks are written by `devflow plan` once the
decisions below are answered.

## Decisions

- [ ] **`D-10-1` · `needs-decision` — Does the Observer gain these sources, or does a
  second read-only process carry them?**
  Adding a broker credential and a Supervisor log permission to the Observer changes
  its security posture (ADR-011 argues posture, not just write). The owner decides
  between extending the Observer (simpler install, larger blast radius) and a separate
  read-only "Evidence" binary/App (cleaner boundary, two installs).

- [ ] **`D-10-2` · `needs-decision` — Supervisor permission level for logs**
  Reading App and host logs needs a Supervisor role beyond what the current App
  manifest grants. Which role, and is it acceptable? Reuse the P0-06 permission
  evidence before asking.

- [ ] **`D-10-3` · `needs-decision` — Redaction policy for dashboard configs and logs**
  What is dropped, what is hashed, and whether the owner may opt categories back in
  per request. A dashboard config is closer to a user-authored document than an entity
  record, so the existing rules may not transfer unchanged.

## Phase Definition of Done

- Each source above is readable through a typed, bounded, audited tool; none takes a
  route, path, topic or query.
- A test asserts the deny set, including `supervisor/api`, is unchanged and still
  refused independently of the new readers.
- Redaction tests cover tokens, passwords, addresses and personal names in dashboard
  configs and logs; truncation and `unsupported` are explicit in responses.
- The MQTT credential is read-only and topic-scoped, and the install docs say how to
  create it.
- The Observer's write-incapability is provably unchanged.
- `make check` is green.
