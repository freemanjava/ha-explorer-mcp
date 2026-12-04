# Journal — Phase 10

### 2026-12-03 · P10-01
Document-only review: §4 T11–T16, ADR-014, the §11.2/§15.2 planned deltas, the exact allow/deny table in the phase's Design Notes, F-43 re-triaged `defer`, and CLAUDE.md's "Not Yet" bullet now points at Phase 10.
**Surprise:** GET-only does not make `manager` safe. `/backups/<slug>/download` and another App's `/addons/<slug>/info` are reads that carry secrets, so `P10-06` gained refusal item #7. On MQTT, a CONNECT Will is a publish the broker makes for the client, and a reused client id evicts Zigbee2MQTT, so `P10-09` gained #9 and #10. §4's table had been split in two by the T5 paragraph since phase 08; the paragraph now sits below the table.
**Left open:** the `manager` regex's full path list is from the 2026-08-23 source reading, never observed live. The refusals don't depend on it because the allow-list is exact.

### 2026-12-03 · P10-02
Probes in `cmd/spike` (`SPIKE_EXTENDED=1`), research file and invented fixtures; Lovelace, four log routes and Z2M observed on the Pi.
**Surprise:** `lovelace/config` with a `url_path` returned the default dashboard's exact bytes (F-60); Core's proxy answers 401 for `/api/hassio/addons` while App logs work with a known slug; Mosquitto credentials are not in any App option, so a probe user was needed.
**Left open:** retained payload sizes and the non-admin Lovelace answer were not measured.

### 2026-12-04 · P10-03
`internal/policy/text.go` (categories, D-10-3 decision table, overlap rank, shape and registry-name classifier) and `internal/redact/text.go` (`TextScrubber`: cap, ANSI strip, process-stable HMAC tokens, per-category counts).
**Surprise:** the box assumed `redact` already had a per-process token. It had only per-response ones, so the HMAC token is new. Whole-text regexp passes cost 78 ms per 128 KiB, and running patterns only on keyword hits and address-character runs brought that to 13 ms. Under `-race` the IPv6 pattern is about 25 times slower, so the time-bound test scales its budget by a race build tag.
**Left open:** a one-character name or secret masks every standalone occurrence (F-61). `std::x` and `[::]` read as IPv6 and get masked (F-62). Both `defer`.

### 2026-12-04 · P10-04
`internal/ha/lovelace` (`MapConfig`, `MapResources`, `Reader`), `model/dashboard.go`, three allow-listed reads plus `LovelaceConfigCommand`. Spike now tries every `url_path`.
**Surprise:** F-60 was the probe's blind spot, not a bug: only the first `url_path` was tried, and it equals the default. Of three, one is 20 KB with `sections` views and no top-level cards, one is 27 bytes (`strategy` only).
**Left open:** the non-admin answer for the Lovelace commands is still unobserved; `get_dashboard` (`P10-05`) maps it to `unsupported` by `ErrUnsupported`.

### 2026-12-04 · P10-05
`internal/mcp/dashboard_tools.go`, catalog row, `Options.Dashboards`, wired in `cmd/server` through `lovelace.NewReader(manager)`; catalog 23 → 24 with README, §9 and CLAUDE.md rule 6.
**Surprise:** `DashboardCard` nests itself, so the SDK cannot infer an output schema (same as `LogicNode`); output type is `any`.
**Left open:** the non-admin answer is still unobserved (mapped to `unsupported` via `ErrUnsupported`); template text uses `Redactor.Text`, the `TextScrubber` is wired at `P10-08`. F-61 re-triage at `P10-08` unchanged.

### 2026-12-04 · P10-06
`hassio_role: manager` in `addon/config.yaml` (manifest test pins it to exactly `manager`). Gateway allows GET on `/core/logs`, `/supervisor/logs`, `/host/logs` and `/addons/{slug}/logs` (slug grammar regexp), and `gateway_logroutes_test.go` walks the whole refused table. A deliberate loosening of the slug check or of the prefix check fails 4–6 subtests.
**Surprise:** the caller guard (`TestGateway_AllowList_EveryEntryHasACaller`) cannot pass in a gateway-only box. The three log constants sit in `awaitingCaller`, an exemption that fails once a caller exists, so `P10-07` has to delete it. The parameterized App-log shape is not a map key, so that guard never sees it.
**Left open:** not observed on the Pi. The App token's answer at `manager` is still only inferred from P10-02's admin-token run through Core's proxy; `P10-12` observes it.

### 2026-12-04 · P10-07
`internal/ha/logs.Reader` over `SupervisorClient.OpenLog`: `Range: entries=:-N:N` from a bounded int (clamped to 500), 64 KiB read cap, first-N lines kept, truncation marked; 403 → `ErrPolicyDenied`, unreachable → `ErrUpstreamUnavailable`, a dropped stream is an error, never a short log. Wired as `Options.Logs`; `awaitingCaller` deleted.
**Surprise:** the caller guard reads method bodies, so the source→route switch had to sit inside `OpenLog` itself, and `internal/ha/*` subpackages do not count as "outside ha", so only the `supervisor.OpenLog` method value in `cmd/server` gives the routes a caller.
**Left open:** the Range form `entries=:-N:N` is P10-02's admin-token observation; the App token at `manager` is observed at `P10-12`.

### 2026-12-04 · P10-08
`get_logs` (25th tool) over `logs.LogReader`: closed source set, `app` iff `source=app`, slug grammar and installed-set check, `lines` 0–500. One process `TextScrubber`, applied per line; counts in `Scrubbed`; text only in `untrusted_text`.
**Surprise:** the SDK validates output against the inferred schema, so a nil `Scrubbed` map failed as `null` where `object` was wanted; it is always a map now.
**Left open:** registry names (D-10-7) are not wired, so they pass under `mask`/`deny` (F-63). The 512 KiB response cap is above the reader's 64 KiB, so it is a guard that only a different reader would trip.

### 2026-12-04 · P10-09
`internal/mqtt`: a 3.1.1 subscriber subset. It encodes CONNECT, SUBSCRIBE, PINGREQ and DISCONNECT only, through `frame`'s table, and a source test pins every call site. Two reads: `Devices` (bridge/devices) and `Device(name, listen)` (state + availability). Errors wrap the `ha` sentinels. Tested against a fake broker over real TCP.
**Surprise:** MQTT has no end-of-retained marker. "Retained only" is a timed window after SUBACK, cut short once every exact filter has delivered its one retained message, so a topic with nothing retained always costs the full `RetainedWait`.
**Left open:** some brokers accept a SUBSCRIBE the ACL denies (SUBACK 0x00) and then deliver nothing, which would read as "none retained". With `P10-10`'s `topic read <base>/#` ACL that cannot happen; `P10-12` observes a misconfigured user on Mosquitto. Not wired into `cmd/server`.

### 2026-12-04 · P10-10
`loadMQTT` reads the five `mqtt_*` options once; no host means disabled with a reason, a wildcard base refuses start. Password joins the redaction secrets. Schema, INSTALL §5 and manifest/docs tests landed.
**Surprise:** the schema's `str?`/`port?` keys are absent, not empty, when unset, so the defaults (port 1883, base `zigbee2mqtt`) live in code, not in `options:`.
**Left open:** the client is built but not yet in `mcp.Options` (`P10-11`).

### 2026-12-04 · P10-13
`internal/mcp/names.go` builds the registry name set per call (nil under `allow`, `ErrUpstreamUnavailable` when unreadable or unwired under `mask`/`deny`); `policy.NewTextClassifier` drops one-rune and letterless names; `get_logs` and its description use it.
**Surprise:** person entities need no separate read, they are registry entities already; the name set is entity name (original name as fallback), device name and area name.
**Left open:** `P10-11` must pass the same `registryNames` to its scrubber.

### 2026-12-04 · P10-14
`githooks/check-identity` (pending, range, email modes) plus `check-identity-test` run by `make check`; pre-commit, a CI `identity` job and a `hooks` Makefile guard use it. `main`'s whole history passes.
**Surprise:** a hint in the failure message containing `@users.noreply.github.com` tripped the no-leak assertion for a bare-suffix address; that case was dropped as unrealistic.
**Left open:** the CI range forms are tested locally, not yet run on GitHub.

### 2026-12-04 · P10-11
`get_mqtt_messages`: device checked against retained `bridge/devices` before its topics are subscribed; payloads scrubbed with the per-call registry set; topic never returned, only `kind`.
**Surprise:** a nil `Scrubbed` map fails the SDK's output schema through the server, but not a direct call; `get_logs`' unsupported path has the same bug (F-65).
**Left open:** caps and budget class stay provisional until `P10-12` measures them.

### 2026-12-04 · P10-15
`unsupportedLog` sets `Scrubbed` to an empty map; two through-the-server tests (core reader down, app source with no Supervisor reader) plus refusal/unknown-slug staying errors.
**Surprise:** the SDK reports a nil map as a schema failure only through the real transport; the direct `getLogs` tests could not see it.

### 2026-12-04 · P10-12
Measured every new tool under `mask`, `allow` and `deny` on the Pi; F-67 reproduced and fixed with a `live_read` class (30 s window, 40 s deadline, D-10-11); note written; version `1.2.0`; F-68…F-72 filed.
**Surprise:** the audit line is INFO, so `log_level: debug` was never needed; a rejected `busy` call leaves no audit line; the scrubber masks the protocol key `linkquality`.
**Left open:** no CPU/memory measured; the `allow`-only template path was not exercised (no template text on this dashboard); F-66, F-68, F-69 wait for `plan`.

### 2026-12-04 · ordering rationales moved from `NEXT.md` (`plan` for F-66/F-68/F-69)

**Earlier rationale (2026-12-04, `plan` for F-59/F-61/F-63/F-64).** `P10-13` first: `get_logs` ships a description
claiming name masking that does not happen, and `P10-11` then reuses the builder instead of retrofitting it. `P10-14`
next: cheap, and it guards every commit after it. Then `P10-11`; `P10-12` stays last and observes all three tools with
names masked. `defer`s re-triaged: F-61 → `queue-next` (into `P10-13`); the other eight unchanged, since no trigger fired.

**Earlier rationale (2026-12-03, `plan` for F-58).** `P10-01` first: the security review is half of the phase gate and
fixes the exact allow/deny lists the code boxes implement. `P10-02` before any reader: every mapper rests on shapes nobody
has observed. `P10-03` is shared by all three tools and needs no facts. Then dashboards end to end (no new permission),
logs (the `manager` role), MQTT last (new credential and new protocol code). `P10-12` last: one Pi deploy observes all
three. `defer`s re-triaged, unchanged: no trigger fired (F-43 is re-triaged inside `P10-01`).

### 2026-12-04 · P10-16
Read Zigbee2MQTT 2.14.4 (commit 11eb3b1) in source; note `docs/research/2026-12-04-z2m-friendly-names.md`. No Pi observation.
**Surprise:** validation has no reserved words; the get/set regex excludes only `bridge/`, so `bridge/state` or `x/set` are legal names that collide.
**Left open:** the rest of `bridge/info`'s settings copy was not audited for sensitive fields.

### 2026-12-04 · P10-17
D-10-12 recorded: widen to `/` names under four rules (list membership, grammar, reserved levels, no overlap with another listed device); grammar, §4 T15 and `P10-18`'s DoD amended.
**Surprise:** the risk is not reach (filters stay exact and under the ACL) but misattribution; the bare single-level name `bridge`, allowed today, falls to the same rule.
**Left open:** group-name collisions (`bridge/groups` is outside the filter set) — F-73 `defer`.

### 2026-12-04 · P10-18
`mqtt.ValidateDeviceName` (grammar, reserved levels) called by the tool and by `deviceSubscriptions`; rule 4 overlap in `deviceListed`; each refusal has its own reason with the rename hint, none echoes the name.
**Surprise:** a "reason never echoes the name" assertion fails for names like `bridge` or `#`, because the reason legitimately quotes the rule; the check uses a distinctive name instead.
**Left open:** code was written before its tests this cycle (tests added and green before closing).

### 2026-12-04 · P10-19
Note `docs/research/2026-12-04-button-card-shapes.md`: button-card 4.1.2; the default dashboard is YAML mode, read by masked `grep` in the Terminal App; 38 cards = 32 plain `entity`, 3 `triggers_update` only, 1 `states['…']` in `variables` only, 2 naming nothing; 0 template-inherited.
**Surprise:** F-68's premise (entity inherited from a template) is not what the owner's dashboard shows, and the UI-mode "Home" dashboard has no button-card at all; 33 more cards sit in popups under `tap_action`.
**Left open:** `P10-20` must be re-planned (F-74, F-75); `settings`, `tilt` and `extra_styles` templates unread.

### 2026-12-04 · P10-21
Note `docs/research/2026-12-04-mosquitto-acl.md`: read App 7.1.3 / Mosquitto 2.1.4 / go-auth 3.0.0 source, then observed on the Pi with the owner. The App's nginx answers `/superuser` and `/acl` with 200, so go-auth grants every login first and the native `acl_file` is never reached; `ha_inspector` read and wrote `canary/#` under the ACL.
**Surprise:** F-66's worry (an ACL cutting off HA and Zigbee2MQTT) and its goal (a read-only layer) are both void: the custom ACL does nothing.
**Left open:** `get_mqtt_messages` after the change was not run; `P10-22`, `P10-23` need a re-plan.

### 2026-12-04 · P10-20
`walker.scan` now carries a card scope (nil at view/section level): entity keys of D-10-14 rule 1 go to the card at any depth, `card`/`cards` of the right shape become `Children` (rule 2), so popups, action targets and `custom_fields` are mapped without naming a plugin.
**Surprise:** a stack as a popup root contributes only its `cards` as children; its own keys go to the parent, so the child count is one less than a naive reading.
**Left open:** `Entities` is still `null` for a card naming none, no `Unresolved` marker (`P10-24`).

### 2026-12-04 · P10-24
`cardScope` now holds a marker set; `walker.text` takes the scope, recognises `[[[ ]]]` as a template and marks `javascript`/`jinja`, and a card's `template` key marks `template_ref`. `markUnresolved` sorts the set and bumps `UnresolvedCards`; `dashboardPrivacy.entities` returns `[]` for a card naming none.
**Surprise:** a `defer` to settle the marker would have been lost: `card()` returns a copy of the local before deferred code runs, so the call is explicit.
**Left open:** observing it on the Pi (`P10-23`); the minor version bump (`1.3.0`) is applied there.

### 2026-12-04 · P10-22
`INSTALL.md` §5 drops the ACL block and says the Mosquitto App grants every login every topic, so read-only is the binary's; the architecture doc (T15, ADR-014, D-10-12 text), `mqtt/client.go`, README and both "unconfigured" reasons no longer promise a read-only broker; the `P10-10` #4 test now asserts the honest wording.
**Surprise:** the "read-only broker user" claim sat in six places, two of them strings the tool returns to the client.
**Left open:** observing the login as §5 now describes it (`P10-23`).

### 2026-12-04 · P10-23
Observed App 1.2.0 on the Pi: the slash-name device is read (`unsupported` gone), MQTT reads with no ACL, the default dashboard returns `entities: []` with `Unresolved` tokens (63 button-cards: ~53 with entities, ~10 marked, none bare); ~28 popup button-cards mapped against 33. Version set to `1.3.0`; F-66, F-68, F-69, F-74, F-75 closed.
**Surprise:** the Pi's `1.2.0` image already held every fix; the dashboard answer reports `Truncated: true` at 139 cards, cause unchecked.
**Left open:** a message body for the slash-name device (the sensor was idle); the owner merges, tags `v1.3.0` and pushes.
