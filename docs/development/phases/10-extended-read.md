# Phase 10 — Extended Read (Dashboards, Logs, Raw MQTT)

**Milestone:** post-v1.1 (extends the Observer; independent of Phases 06–07) · **Target version:** v1.2

> ⚠️ **Gated phase, gate opened 2026-12-03.** The owner answered D-10-1…D-10-3 at the
> 2026-12-03 `plan`. The other half of the gate, a fresh security review of the new read
> surface, is task **`P10-01`**, and **no code lands before it closes**. This phase widens
> what the Observer can read. It needs nothing from Phase 07 and must not be built on a
> write path.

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
internal/ha/lovelace/    # typed reader + mapper for dashboard config and resources (P10-04)
internal/ha/logs/        # bounded Supervisor log reader (P10-07)
internal/mqtt/           # read-only MQTT 3.1.1 subscriber subset, no PUBLISH encoder (P10-09)
internal/redact/text.go  # free-text scrubber: carries out the decision (P10-03)
internal/policy/text.go  # free-text classification: makes the decision (P10-03)
internal/mcp/            # dashboard_tools.go, log_tools.go, mqtt_tools.go
```

`internal/mqtt` sits beside `internal/ha`, not inside it: the broker is not Home
Assistant, has its own credential and its own failure modes, and `internal/ha`'s
gateway allow-list has nothing to say about it.

## Design Notes

- **No tool accepts a route, command, path, topic pattern, query or code.** A log tool
  takes a source from a closed set, an App slug checked against the installed set, and
  a bounded line count. The MQTT tool takes a device name from Zigbee2MQTT's own device
  list and a bounded duration. The topic is constructed server-side.
- **The deny set stays in front.** `supervisor/api` remains refused by name. Logs go
  through a purpose-built typed reader, not by loosening that entry, and the new reader
  is covered by the same single-chokepoint test as F-18.
- **The Supervisor role no longer bounds anything useful (D-10-2).** At `manager`,
  Supervisor itself would let this App's token install, update and remove Apps and
  reboot the host. Read-only towards Supervisor rests on the gateway's GET allow-list
  alone, as it already did for `supervisor/api` (F-13). Tests assert it, path by path.
- **Privacy is the hard part, not transport.** Dashboard config and logs contain names,
  addresses, device identifiers and sometimes secrets. Responses pass through the
  existing redaction pipeline *and* the free-text scrubber (D-10-3, D-10-7), honour the
  privacy profile as `get_automation_logic` does (D-09-5, D-09-6), and carry the
  `PrivateExcluded` count like other tools.
- **Everything is bounded.** Line count and bytes per call; truncation is marked, never
  silent. An unavailable source returns `unsupported` with a reason, not an empty
  result (doc §18).
- **MQTT needs its own credential** (D-10-8): a broker user with `read` only on the
  Zigbee2MQTT base topic, set in App options, never reusing an existing login and never
  fetched from Supervisor's `/services/mqtt`. A retained-message read is preferred to a
  live subscription; a live window is a separate, budgeted call.
- **Evidence order, not guesswork.** The log tool exists so a restart is not the only
  tool: operators should read the stale window *before* restarting HA, which destroys
  it. Documentation for these tools says so.
- **Not a shell, not SSH.** No path in this phase executes anything on the host.

### Allow/deny lists (`P10-01`, ADR-014)

Settled by the `P10-01` review. `P10-04`, `P10-06` and `P10-09` implement them verbatim, and
anything beyond them is a new review, not an edit. Every list stays **exact-match**: no
prefix, no pattern, and one parameterized shape (`/addons/{slug}/logs`). The "refused" rows
are what each box's test names explicitly. Everything unlisted is refused anyway, because
the allow-lists fail closed.

**Grammars.** *App slug:* `^[a-z0-9][a-z0-9_-]{0,63}$`. That excludes `/`, `.`, `%`, `?`,
`#`, `\`, whitespace and NUL by construction. A slug `P10-02` observes outside it is a
finding, not a widening. *Dashboard `url_path`:* `^[a-z0-9][a-z0-9_-]{0,63}$`, then
membership in `lovelace/dashboards/list`. *MQTT base topic:* one or more `/`-separated
levels, each non-empty, none containing `+`, `#` or NUL, and the first not starting with `$`.
*MQTT device name* (amended by D-10-12, `P10-17`, 2026-12-04): exactly a name in
`bridge/devices`; non-empty, no `+`, `#`, NUL or control character; `/`-separated levels,
each non-empty; first level not `bridge`, no later level `set` or `get`, last level not
`availability` (ASCII case-insensitive); no other listed device named after a leading part
of it or named `<name>/availability`. Anything else is answered `unsupported`, with which
rule failed and that renaming the device in Zigbee2MQTT makes it readable. The SUBSCRIBE
row below is unchanged in form: the `<device>` in its two filters may now span levels.

**Core WebSocket — `P10-04`.** Each enters `allowedCommands` only once `P10-02` has seen it
answer, as every entry has since `P1-02`.

| command | payload the reader sends | why |
|---|---|---|
| `lovelace/dashboards/list` | none | the `url_path` set `get_dashboard` checks against |
| `lovelace/config` | `url_path` (omitted for the default dashboard), `force: false` as a constant | the dashboard config |
| `lovelace/resources` | none | resource URLs, to show stale `/hacsfiles/...` entries |

Refused before transmission (`P10-04` #1): `lovelace/config/save`, `lovelace/config/delete`,
`lovelace/resources/create`, `lovelace/resources/update`, `lovelace/resources/delete`,
`lovelace/dashboards/create`, `lovelace/dashboards/update`, `lovelace/dashboards/delete`.
The named deny set stays exactly `{supervisor/api}` (`P10-06` #3).

**Supervisor REST — `P10-06`.** GET only, with the method checked before the route, as now.

| route | shape | first role that grants it |
|---|---|---|
| `/core/logs` | exact | `homeassistant` (`manager` includes it) |
| `/supervisor/logs` | exact | `manager` |
| `/host/logs` | exact | `manager` |
| `/addons/{slug}/logs` | exactly three segments, slug by grammar | `manager` |

Request headers are constants, never parameters. `Accept` is the type `P10-02` observes.
`Range: entries=…` is built only from a bounded integer, and only if `P10-02` shows it
bounds the read. No route carries a query string or a fragment.

| refused before any byte leaves | why | test |
|---|---|---|
| any non-GET on the four routes | no write path | `P10-06` #2 |
| `/addons/<slug>/{install,uninstall,update,start,stop,restart,rebuild,options,stdin}`, `/store/*`, `/host/{reboot,shutdown,options}`, `/core/{restart,stop,update,rebuild}`, `/supervisor/{update,restart,options}`, `/os/*`, `/network/*`, `/docker/*`, `/mounts*`, `/security/*` | the write families `manager` grants; Supervisor ignores the method | `P10-06` #1 |
| `/core/logs/follow`, `/supervisor/logs/follow`, `/host/logs/follow`, `/addons/<slug>/logs/follow`, `…/logs/boots/*`, `…/logs/latest`, `/host/logs/identifiers/*` | unbounded streams and unreviewed variants | `P10-06` #6 |
| `/backups*` (including `/backups/<slug>/download`), `/addons/<slug>/info`, `/addons`, `/addons/self/options/config`, `/auth*`, `/discovery*` | GET-capable reads that carry secrets: a whole backup, another App's configured options, this App's own `http_secret` | `P10-06` #7 |
| `/services*` | the HA integration's broker login (D-10-8) | `P10-06` #4 |
| `/core/api/*`, `/core/websocket` through the Supervisor client | Core is reached only through its own gateway | `P10-06` #7 |
| a slug with `/`, `..`, `%2f`, uppercase, empty, or over 64 bytes | path escape | `P10-06` #5 |

**MQTT — `P10-09`.** There is no gateway here. The lock is what the encoder can emit, plus
the encoder alone (D-10-13: the Mosquitto App's ACL cannot add a second lock).

| item | exact value | test |
|---|---|---|
| packets encoded | CONNECT, SUBSCRIBE, PINGREQ, DISCONNECT, and nothing else | `P10-09` #1 |
| packets decoded | CONNACK, SUBACK, PUBLISH, PINGRESP; anything else is a protocol error and closes the connection | `P10-09` #10 |
| CONNECT | protocol level 4; clean session 1; Will flag, Will QoS and Will retain 0 (a Will is a publish the broker makes for the client); username and password from options | `P10-09` #9 |
| client id | `ha-inspector-` plus a random suffix per connection, never configurable (a reused id makes the broker drop the other client, Zigbee2MQTT included) | `P10-09` #9 |
| SUBSCRIBE | requested QoS 0 only; filters exactly `<base>/bridge/devices`, `<base>/<device>`, `<base>/<device>/availability` | `P10-09` #2, #10 |
| PUBLISH received at QoS > 0 | protocol error: there is no PUBACK to send | `P10-09` #10 |
| broker ACL | none enforceable: the Mosquitto App grants every login every topic (D-10-13); the login should still be created with no other use | `P10-10` #4, `P10-22` |

## Decisions

D-10-1…D-10-3 decided by the owner at the 2026-12-03 `plan`, with the P0-06 permission
evidence (`docs/research/2026-08-23-supervisor-permissions.md`) in hand. D-10-4…D-10-8
were settled in the same `plan` to make the tasks spec-following. The owner may
overturn them at review.

- [x] **D-10-1 — The Observer gains all four sources; no second App** — owner, 2026-12-03 (F-58)
  Dashboards, Core/Supervisor/host/App logs and raw MQTT are read by this binary and
  shipped in this App. **Accepted risk:** the Observer now holds a `manager` Supervisor
  role (D-10-2) and a broker credential (D-10-8), so a gateway defect costs more than it
  did in v1.1. ADR-011's Observer/Admin split is unaffected, because no write path is
  linked in. Recorded as ADR-014 (`P10-01`). **Rejected:** a split by posture (dashboards
  and Core logs in the Observer, Supervisor-role logs and MQTT in a separate "Evidence"
  App). That was the agent's recommendation, a cleaner boundary at the cost of a second
  install. Also rejected: everything in a separate App, two installs even for dashboards
  alone.

- [x] **D-10-2 — `hassio_role: manager`** — owner, 2026-12-03 (F-58)
  App logs (`/addons/<slug>/logs`, Zigbee2MQTT's included), `/host/logs` and
  `/supervisor/logs` first open at `manager`. `/core/logs` opens at `homeassistant`,
  which `manager` includes. **Accepted risk:** Supervisor's role check ignores the HTTP
  method, so for this token it would allow App install/update/uninstall, host reboot,
  network changes and Core restart. The only read-only lock towards Supervisor is then
  the gateway's allow-list. **Compensating control (`P10-06`):** the allow-list grows by
  exactly four GET path shapes, and a table test asserts every write-capable path the
  `manager` regex grants is refused before transmission. **Rejected:** staying at
  `default` with Core's `system_log/list`, which covers half of F-58 and no Zigbee2MQTT
  log. Also rejected: `homeassistant`, which still reaches no App log.

- [x] **D-10-3 — Redaction is profile-only, as D-09; no per-request opt-in** — owner, 2026-12-03 (F-58)
  *Secrets are stripped under every profile:* bearer strings, JWT-shaped tokens,
  `token=`/`password=`/`api_key` style key–value pairs, URL userinfo and `access_token`
  query values, plus the exact values of this process's own secrets (`SUPERVISOR_TOKEN`,
  `http_secret`, the broker password).
  *Identifiers* (IPv4/IPv6, MAC, IEEE `0x…` addresses, registry-known names per D-10-7)
  are kept under `allow`. Under `mask` and `deny` they are replaced by `redact`'s
  existing per-process stable token, so the same device still correlates across lines
  and across tools. `deny` additionally masks PRIVATE entity ids (D-09-4).
  Dashboard templates follow D-09-6 and ship only under `allow`.
  **This knowingly widens rule 6's echo exception:** log text is returned under every
  profile, scrubbed, in `untrusted_text` fields, because a log withheld is no log at
  all. Nothing in the server reads it. CLAUDE.md rule 6 is extended when the tools land
  (`P10-08`, `P10-11`).
  **Rejected:** scrubbing identifiers under every profile, which loses the address that
  ties a Zigbee2MQTT line to an HA device. Also rejected: per-request opt-in, which lets
  a tool parameter widen exposure, and HA-authored text (T2) can talk an agent into
  setting it.

- [x] **D-10-4 — Three new tools: `get_dashboard`, `get_logs`, `get_mqtt_messages`** — agent, 2026-12-03 `plan`
  The catalog goes from 23 to 26 tools. Each one moves architecture doc §9, the README
  and the catalog drift tests with it.
  - `get_dashboard(dashboard?)`: `dashboard` is a `url_path` checked against
    `lovelace/dashboards/list`; omitted means the default dashboard. It returns the
    mapped config plus the resource list.
  - `get_logs(source, app?, lines?)`: `source` ∈ `core|supervisor|host|app`. `app` is
    required iff `source=app`, passes the slug grammar and must be in the installed set
    from `/supervisor/info`. `lines` is bounded by a named constant.
  - `get_mqtt_messages(device, listen_seconds?)`: `device` is a Zigbee2MQTT friendly
    name from its retained `bridge/devices`. `listen_seconds` is 0 (the default, retained
    only) up to a named cap.

  Budget classes are set from `P10-12`'s measurement. **Rejected:** one `get_evidence`
  tool with a source switch, which mixes three response shapes. Also rejected: one tool
  per log source, four near-identical tools.

- [x] **D-10-5 — MQTT is a hand-rolled 3.1.1 subscriber subset with no PUBLISH encoder** — agent, 2026-12-03 `plan`
  `internal/mqtt` encodes CONNECT, SUBSCRIBE (QoS 0), PINGREQ and DISCONNECT, and only
  *decodes* PUBLISH. **Why:** rule 1 and ADR-008 make read-only a property of what is
  linked in. Any general client (`eclipse/paho.mqtt.golang`) links a `Publish` method,
  and one publish to `zigbee2mqtt/<device>/set` switches a light. So there are two locks:
  no encoder in the binary, and a read-only broker ACL. CLAUDE.md's "never hand-roll the
  wire protocol" is about MCP; this is a deliberate, tested exception (`P10-09`).
  **Rejected:** a pinned paho client, which is mature but links a write path and adds
  dependencies on a Pi. Also rejected: MQTT over WebSocket, which adds a layer for
  nothing.

- [x] **D-10-6 — Dashboard config is mapped, never returned verbatim** — agent, 2026-12-03 `plan`
  The config is a tree bounded by node and depth caps. Scalars are typed by the D-09-2
  grammar. Entity ids follow the profile (D-09-4). Template strings (Jinja `{{`/`{%`
  and button-card `[[[ … ]]]`) go to `untrusted_template` under `allow` only (D-09-6).
  Other free text (titles, names, markdown bodies) is withheld and counted (D-09-2).
  Resource URLs are returned with userinfo and query stripped: the path is what shows a
  stale `/hacsfiles/...` resource. **Rejected:** verbatim config after scrubbing. That is
  simpler, but it breaks D-09-2's withhold-free-text rule for one tool, and a dashboard
  is mostly free text.

- [x] **D-10-7 — "Personal names" means names the registry knows** — agent, 2026-12-03 `plan`
  The name set is built from person entities and the user-visible names of devices,
  entities and areas. It is replaced deterministically: transforming data, not
  branching on it (rule 6). A name the registry does not know passes, and the tool
  descriptions say so. **Rejected:** heuristic name detection, whose misses and false
  hits are both unbounded and untestable.

- [x] **D-10-8 — The broker credential comes from App options only** — agent, 2026-12-03 `plan`
  Options: `mqtt_host`, `mqtt_port`, `mqtt_username`, `mqtt_password` (type `password`)
  and `mqtt_base_topic` (default `zigbee2mqtt`, no wildcard characters). All optional:
  unset means `get_mqtt_messages` answers `unsupported` with that reason. Never
  Supervisor's `/services/mqtt`, which hands out the HA integration's own broker login,
  one that can publish. The gateway keeps `/services*` refused, and a test asserts it.
  **Rejected:** discovery through `/services/mqtt`. It is zero-config, but it is exactly
  the credential the design notes forbid.

- [x] **D-10-9 — The name set is built per request from the cached readers, with a floor in the classifier, and fails closed** — agent, 2026-12-04 `plan` (F-63, F-61)
  The builder is `internal/mcp/names.go`. It collects D-10-7's names (person entities, plus
  the user-visible names of devices, entities and areas) through the readers `Options`
  already holds. It lives in `mcp` because those readers are `Options` fields; `policy`
  receives names and never fetches them (`P10-03`). The set is rebuilt on every call that
  needs it, so a rename shows up within the readers' own TTL rather than at a restart, and
  no new cache exists. Under `allow` it is never built: names pass there, and the read
  would cost the Pi for nothing. Under `mask` or `deny`, a failed read fails the tool with
  `ErrUpstreamUnavailable`. Text with names left in, passed off as masked, would break the
  profile's promise (rules 3 and 7). The floor sits in `policy.NewTextClassifier`, so every
  caller gets it. It drops a name of one rune, and a name with no letter in it (`1`, `12`,
  `#3`). Two-rune names (`TV`, a two-character CJK name) stay: masking `TV` costs a little
  readability, but missing a two-character personal name is a leak. Secrets get no floor
  (rule 4, F-61).
  **Rejected:** a set built once at startup, which goes stale after a rename (Appendix B).
  Falling back to unmasked text marked `partial`, which leaks with a flag attached. A
  three-rune floor, which drops real CJK names.

- [x] **D-10-10 — Commit identity is checked as content is: in the hook, in CI, and a missing hook fails `make check`** — agent, 2026-12-04 `plan` (F-59)
  An allowed email ends in `@users.noreply.github.com` or is exactly `noreply@github.com`
  (GitHub's web-flow committer on merges). Any other email is refused, whoever made the
  commit. That includes a contributor's PR from a personal address, which is intended on a
  public repository whose history has been rebuilt once already. One script,
  `githooks/check-identity`, does the shape test. `githooks/pre-commit` calls it for the
  pending author and committer (`git var`), and CI's `secrets` job calls it over the pushed
  range. On a failure it names the field, never the address, because CI logs are public.
  `make check` fails when `core.hooksPath` is not `githooks`, unless `CI` is set (GitHub
  sets it; CI has no hooks and checks with its own layer).
  **Rejected:** an allow-list naming the owner's address, which would put that address in
  the repository. A warning instead of a failure: per F-59, nothing noticed the hook was
  off. `.mailmap`, which changes how names are displayed but not the published patch.
  **Owner-side, outside the tree:** GitHub's "Block command line pushes that expose my
  email".

- [x] **D-10-12 — A device name with `/` is read, unless its topics could be someone else's** — agent, 2026-12-04 `P10-17` (F-69)
  The new review that `P10-01`'s table requires for any widening. Evidence:
  `docs/research/2026-12-04-z2m-friendly-names.md` (Zigbee2MQTT `2.14.4`, read in source).
  **What `/` changes, and what it does not.** The client subscribes to two exact filters,
  `<base>/<name>` and `<base>/<name>/availability`, and never publishes (D-10-5). A name with
  `/` adds topic levels, but every filter stays under `<base>/`, inside the broker ACL
  (`P10-10` #4), with no wildcard. So widening cannot write and cannot read outside the base.
  It can do one thing wrong: subscribe to a topic that belongs to something else, and return
  that traffic labelled as this device's state or availability. That breaks rule 7 (never
  fabricate). It also returns content nobody reviewed for this tool, such as `bridge/info`'s
  settings copy, which the note did not audit field by field. Because both filters are exact,
  a collision means an exact topic match. The rules below rule out each match the note
  names. Where the note could not enumerate the topics, they fail closed (rule 3).
  **Decision: (a), widen.** A name is read only if all of these hold:
  1. It exactly equals a `friendly_name` in the retained `bridge/devices` (as now).
  2. *Grammar:* non-empty, valid UTF-8, and within the existing byte cap. No `+`, `#`, NUL or
     control character. Split on `/`, every level is non-empty (no leading, trailing or
     doubled `/`; Zigbee2MQTT itself accepts an inner `//`).
  3. *Reserved levels (ASCII case-insensitive, to over-refuse rather than rely on a regex
     flag nobody read):* the first level is not `bridge`, and that includes the bare name
     `bridge`, whose availability filter falls under `bridge/`, a namespace the note could
     not fully enumerate. No level after the first is `set` or `get`, which Zigbee2MQTT's
     command parser (`publish.ts:16,46`) would read as a command topic. The last level is
     not `availability`, which is another entity's availability topic.
  4. *No overlap with another listed device (exact, from the same `bridge/devices` read):*
     no listed name equals a proper leading part of the name. For `a/b/c`, that means `a`
     or `a/b`. Anything Zigbee2MQTT publishes under another device's name counts as that
     device's, whatever it is, because per-device topics beyond `<name>` and
     `<name>/availability` were not enumerated. And no listed name equals
     `<name>/availability`, which would publish its state on this name's availability
     filter.

  Rules 2 and 3 are checked before the broker is contacted. Rule 4 needs the device list. A
  name outside rules 2–4 is `unsupported`. Its reason says which rule failed and that
  renaming the device in Zigbee2MQTT makes it readable. It never echoes the name, which may
  be a registry name a `mask` profile hides. A name outside rule 1 stays `ErrNotFound`.
  Rules 3 and 4 also apply to single-level names, so a bare `bridge`, or a name that
  another device's name extends with `/availability`, is now refused. That closes a
  collision which existed before this decision.
  **Accepted residual:** groups. Zigbee2MQTT publishes a group's state at `<base>/<group>`,
  and group names are unique against device names. But they live in `bridge/groups`, which
  is outside `P10-01`'s exact filter set. So a *group* named after a leading part of the
  name, or named `<name>/availability`, can still collide. Rule 3 closes the
  `/availability` form by name alone, so what remains is a group named after a leading
  part. The cost is misattributed traffic from under `<base>/`, already scrubbed: no write,
  no read outside the ACL. Closing it means a fourth filter and a new review. Filed as
  F-73, `defer`.
  **Rejected:** (b), keep the refusal and improve the reason. It is safe, but it leaves
  every `/` device, at least one of them on the Pi (F-69), without MQTT evidence, to guard
  against collisions that rules 3 and 4 close by name. Also rejected: matching Zigbee2MQTT's
  own validation and nothing more. It has no reserved words (note §1), so it would accept
  `bridge/info` and `x/set`. Also rejected: deciding a collision from a message's payload
  shape, which branches on HA data (rule 6, T2).

- [x] **D-10-13 — Read-only rests on the encoder alone; no broker-side second layer** — owner, 2026-12-04 `P10-21` (F-66)
  Evidence: `docs/research/2026-12-04-mosquitto-acl.md` (App 7.1.3, source and Pi). The Mosquitto App's `http`
  backend answers `/superuser` and `/acl` with 200, so a custom `acl_file` is never reached: a login limited to
  `topic read zigbee2mqtt/#` still read and wrote `canary/#`. **Decision:** accept it. The lock is what the encoder
  can emit (D-10-4, D-10-5); `INSTALL.md` §5 stops promising an ACL and says so. **Rejected for now:** a separate
  listener or per-listener settings, untested and costly. **Amends** the "two locks" of D-10-5 and the
  `broker ACL` row above. Reopen if a second layer is wanted later.

- [x] **D-10-11 — A live MQTT window may last 30 s, in its own budget class** — owner, 2026-12-04 `P10-12` (F-67)
  The window cap was 60 s inside a 10 s call deadline, so anything above about 9 s could
  never finish. The Pi run showed a window of N s taking N + 0.02…0.45 s. The owner asked for
  30 s because a person triggering a device by hand cannot line up with an 8 s call.
  `get_mqtt_messages` moves to `ClassLiveRead` (the normal read's limits, 40 s deadline);
  `mqtt.MaxListen` is 30 s; the HTTP write timeout derives from `LongestDeadline()`.
  **Rejected:** capping the window at 8 s (the cheaper line, but unusable for a by-hand
  trigger). Evidence: `docs/research/2026-12-04-extended-read-on-pi.md`.

- [x] **D-10-14 — A card's entities are read wherever its config names one; what cannot be read is marked, not guessed** — agent, 2026-12-04 `plan` (F-68, F-74, F-75, F-76)
  Evidence: `docs/research/2026-12-04-button-card-shapes.md` (`P10-19`). On the install that raised F-68, no
  card inherits an entity from a template. The six cards without `entity` name entities in `triggers_update` (3),
  in `states['…']` inside a `variables` JavaScript template (1), or not at all (2). A further 33 button-cards sit
  in popups under `tap_action`, which the mapper never walks. `!include` arrives expanded: Core's YAML loader
  resolves it before the config reaches the WebSocket. That was observed indirectly in `P10-04`: the 141 KB
  template library that `!include_dir_merge_named` pulls in arrives in the config. **Decision:**
  1. *Entity keys anywhere in a card's own keys.* Up to `maxScanDepth`, the keys `entity`, `entity_id`,
     `entities` and `triggers_update` contribute to the card's `Entities`. Each takes a string or a list, and
     `entities` rows are read as they are today. Only a string that matches the entity-id grammar counts.
     `triggers_update: all` and any other non-id string are withheld, as now. This covers F-75's
     `triggers_update` class, action targets (`tap_action.target.entity_id`) and `more-info` entities.
  2. *Nested cards through `card` / `cards`.* A `card` or `cards` key found anywhere inside a card's other keys
     is walked as that card's `Children`, under `maxCardDepth` and `maxCards`. That covers an action's popup
     and button-card `custom_fields` (F-74). If a popup's root card sits under another key (`popup`, or
     browser_mod's `content`), its entity keys go to the parent card by rule 1, and only the cards under its
     own `cards` become children. No plugin's path is named.
  3. *Unresolved marker.* Each card gets `Unresolved`: a sorted, de-duplicated list from a closed vocabulary.
     `javascript` means a `[[[ … ]]]` string was found in the card's own keys. `jinja` means a `{{` / `{%`
     string was found there. `template_ref` means a `template` key names a library entry the mapper does not
     read. Children carry their own markers. The dashboard gains `UnresolvedCards`, the count of cards with a
     marker. The vocabulary is written by the mapper, never taken from HA, so it ships under every profile.
  4. *`[[[ … ]]]` is a template, as D-10-6 already says* (F-76). It goes to `Templates`, so it is returned
     only under `allow`, and withheld and counted under `mask` and `deny`. Today the code counts it as free
     text, which drifted from D-10-6.
  5. *`Entities` is `[]` when a card names none*, never `null`, through the privacy copy as well.
  **Rejected:** (a) resolving `button_card_templates`, which was the draft's item 1. Nothing of that kind was
  observed on the install that raised F-68. The library is a top-level key that D-10-6 counts and does not read,
  and `template_ref` already tells the reader the card may take more entities from it. Reopen if a
  template-inherited entity is ever observed. (b) Pulling ids out of `states['…']` in JavaScript with a regex.
  It is incomplete by construction (computed keys, `hass.states`), and it would make the mapper parse untrusted
  code. The marker says "may name more" honestly. (c) Mapping any object with a `type` token as a card. That
  would catch card features, header and footer rows, and badges, and pad `CardCount` with things that are not
  cards. (d) Reporting unresolved cards through `partial`. `partial` means the payload had the wrong shape. A
  well-formed template would set it on nearly every button-card dashboard and hide the real shape errors.
  (e) Naming plugin paths such as `browser_mod.data.content`. They break across plugin versions, and rules 1
  and 2 cover them without naming any plugin.

## Tasks

Ordered in `NEXT.md`. Each tool box moves the catalog count, the architecture doc §9
row and the README list with it, as Phase 09 did.

- [x] **`P10-01` · Security review of the new read surface; ADR-014** 🧠 (D-10-1, D-10-2, D-10-3, D-10-5, D-10-8)
  Document-only review, before any code. Architecture doc §4 gains the threats this
  phase adds: the `manager`-role token's blast radius, log and dashboard text as a T2
  vector, broker-credential leakage, and an MQTT publish path. Each comes with its
  mitigation and the later box whose test asserts it. ADR-014 records D-10-1 and D-10-2.
  §15.2's permission baseline is updated to `manager` plus the new options, marked
  "planned, `P10-06`/`P10-10`". The review writes out the **exact** allow-list additions
  (WebSocket commands and REST GET path shapes) and the explicit deny assertions, which
  `P10-04`, `P10-06` and `P10-09` implement verbatim. It re-triages F-43 (plain-HTTP
  bearer secret) now that the secret reads logs. CLAUDE.md's "Not Yet" bullet for these
  sources is replaced by a pointer to this phase.
  **DoD:** ADR-014 is in §24's table. Every new threat in §4 names a mitigation and the
  task id of the test that asserts it. The allow/deny lists exist as a table in the phase
  file's Design Notes. F-43's Outcome carries the re-triage. `make check` green (catalog
  drift unaffected: no §9 row is added here).

- [x] **`P10-02` · Verify the three sources against the Pi** (D-10-4, D-10-6) `blocked:P10-01`
  Extend `cmd/spike` with read-only, shapes-and-costs-only probes; the owner runs it and
  pastes the report.
  - Lovelace: `lovelace/dashboards/list`, `lovelace/config` (the default and one
    `url_path`), `lovelace/resources`. Admin gating, storage vs YAML mode, bytes.
  - Supervisor logs through Core's `/api/hassio/{core,supervisor,host,addons/<slug>}/logs`
    with the admin token. Content type, line format, whether a `Range: entries=` header
    bounds the read, default response size, time to first byte.
  - Zigbee2MQTT: the owner runs `mosquitto_sub --retained-only` on `<base>/bridge/#`
    from the Terminal App. Base topic, which topics are retained, and whether device
    topics are retained (Zigbee2MQTT's default is not).

  **DoD:** `docs/research/2026-12-xx-extended-read-sources.md` exists with each source's
  shape, size and bounding mechanism, ids and names withheld. Invented fixtures matching
  the observed shapes are in `test/fixtures/`. A premise this overturns (e.g. logs cannot
  be bounded server-side, device topics are never retained) is filed as a finding, and
  the boxes it voids are named for re-planning.

- [x] **`P10-03` · Free-text scrubber and its classification** 🧠 (D-10-3, D-10-7)
  `internal/policy/text.go` decides each category's handling per profile.
  `internal/redact/text.go` carries it out, reusing `redact`'s per-process stable token.
  Input is byte-capped before scanning. The registry name set is injected, never
  fetched here.
  **DoD:** written red first.
  1. Every secret shape in D-10-3 is stripped under all three profiles. A planted
     `SUPERVISOR_TOKEN` value that matches no pattern is stripped by exact value.
  2. IPv4, IPv6, MAC, IEEE and a registry name are unchanged under `allow` and tokenized
     under `mask`/`deny`. The same value gets the same token within a process, and
     different tokens across two processes.
  3. Under `deny`, a PRIVATE entity id is masked.
  4. Per-category counts are reported.
  5. Prompt-like text passes through as data only.
  6. Oversized or malformed Unicode yields no panic and a bounded run time.

  `make check` green.
  **As built (2026-12-04):** `redact` had no per-process token, only `Redactor`'s per-response one.
  `TextScrubber`'s token is an HMAC of the canonical value under a key drawn at construction:
  stable for the process, different across processes, and no table grows with the input. One
  scrubber per process, safe for concurrent use, wired by `cmd/server` in `P10-05`/`P10-08`.
  Overlaps resolve by `TextCategory.Rank`: secrets are merged and win, then addresses, then
  entity ids, then names, so an entity id is never split by a name inside it. The input is cut
  back to a line break or whitespace at `MaxTextBytes` (128 KiB), so no secret's head survives
  the cut. ANSI is stripped and UTF-8 repaired before matching (`P10-02`).

- [x] **`P10-04` · Lovelace reader and mapper** (D-10-6) `blocked:P10-02`
  `internal/ha/lovelace/`: a `DashboardReader` interface, mapping to
  `internal/model/dashboard.go`. The gateway WebSocket allow-list gains exactly
  `P10-01`'s read commands.
  **DoD:** written red first, against `P10-02`'s fixtures.
  1. The read commands are allowed. `lovelace/config/save`, `lovelace/config/delete`,
     `lovelace/resources/{create,update,delete}` and
     `lovelace/dashboards/{create,update,delete}` are refused before transmission.
  2. Template strings → `Templates` only. Free text → `Withheld`, counted. No fixture
     string appears in the output (marshal and search).
  3. Resource URLs lose userinfo and query.
  4. An unknown dashboard → `ErrNotFound`; a YAML-mode or unreadable one →
     `ErrUnsupported`. The two stay distinct.
  5. Node/depth caps → `truncated`.
  6. A malformed payload maps partial, no panic.

  `make check` green.
  **As built (2026-12-04):** F-60 verified first: `url_path` selects a dashboard (2 of 3 answers
  differ). `internal/ha/lovelace` holds `MapConfig`, `MapResources` and `Reader`; the three reads
  and `LovelaceConfigCommand` (`force` pinned false) sit in `internal/ha/lovelace_commands.go`.
  Top-level keys other than `views` and `strategy` are counted, not read, so a plugin's 141 KB
  template library neither bloats the output nor fills `Templates`. A `sections` view's cards are
  flattened into the view. A strategy-only dashboard maps `Strategy` with no views, not empty.
  `Dashboard` checks the `url_path` grammar, then the list, before any config frame: unknown or
  ungrammatical is `ErrNotFound`; YAML mode and HA's `config_not_found` are `ErrUnsupported`.
  `Resources` also returns `partial`, so a dropped entry is not read as absent.

- [x] **`P10-05` · Tool `get_dashboard`** (D-10-4, D-10-6, D-10-3) `blocked:P10-03,P10-04`
  `internal/mcp/dashboard_tools.go`, plus a catalog row. The response carries provenance
  and `partial`/`truncated`/`unsupported`. The catalog count goes to 24, with the §9 row
  and the README moving too. CLAUDE.md rule 6's exception names this tool's
  `untrusted_template`.
  **DoD:** written red first.
  1. Parity: the schema accepts no free-form route/command/path/query, and `dashboard`
     passes the `url_path` grammar.
  2. A template appears only under `allow`.
  3. A PRIVATE id never appears under `deny`.
  4. A non-admin principal gets `unsupported` with a reason, if `P10-02` shows the
     commands are admin-gated.
  5. The byte cap → `truncated`.
  6. The token never appears in the response.

  `make check` green.
  **As built (2026-12-04):** `internal/mcp/dashboard_tools.go`; catalog row after `list_apps`; the
  catalog is 24. Output type is `any` (`DashboardCard` nests itself, as `LogicNode` does). Resources
  ride in the same response (`Resources`, `ResourcesPartial`, `ResourcesUnavailable`: a failed read is
  not an empty list). Template text goes through `redact.Redactor.Text` like `get_automation_logic`,
  not the `TextScrubber`: wiring that and the registry name set is left to `P10-08`, the first tool
  whose free text needs it. The byte cap drops whole views from the end, then templates.

- [x] **`P10-06` · `hassio_role: manager` and the four log routes** 🧠 (D-10-2, D-10-8) `blocked:P10-01`
  In `addon/config.yaml`: `hassio_role: manager`, with the security comment rewritten to
  say the role no longer bounds Supervisor writes. The gateway's Supervisor REST
  allow-list gains GET on `/core/logs`, `/supervisor/logs`, `/host/logs` and
  `/addons/{slug}/logs`, with the slug checked by grammar. Nothing else changes.
  **DoD:** written red first.
  1. A table test over every write-capable path family the `manager` regex grants
     (`/addons/<slug>/{install,uninstall,update,start,stop,restart,rebuild,options}`,
     `/store/*`, `/host/{reboot,shutdown,options}`, `/core/{restart,stop,update,rebuild}`,
     `/supervisor/{update,restart,options}`, `/os/*`, `/network/*`, `/backups*`,
     `/docker/*`): each is refused before any byte leaves.
  2. Non-GET on the four log paths is refused.
  3. The named deny set, including `supervisor/api`, equals a golden list.
  4. `/services*` is refused.
  5. A slug containing `/`, `..` or `%2f` is rejected.
  6. The `follow`, `boots`, `latest` and `identifiers` log variants are refused (Design Notes table).
  7. The secret-bearing GETs in the Design Notes table are refused, `/backups/<slug>/download` and
     another App's `/addons/<slug>/info` among them, and so are `/core/api/*` and `/core/websocket`
     sent through the Supervisor client.

  `make check` green.

- [x] **`P10-07` · Bounded Supervisor log reader** (D-10-4) `blocked:P10-02,P10-06`
  `internal/ha/logs/`: a `LogReader` interface. It streams the response and stops at a
  line cap and a byte cap (named constants citing `P10-02`). It uses the `Range` bound
  where `P10-02` showed it works.
  **DoD:** written red first, against a fake Supervisor (`httptest`).
  1. The caps hold on an endless body, which is reported `truncated`.
  2. Supervisor absent → `ErrUpstreamUnavailable`, which the tool reports as
     `unsupported` with a reason.
  3. Context deadline honoured.
  4. A connection dropped mid-stream is never reported as a complete read.
  5. A 403 from Supervisor → `ErrPolicyDenied`, distinct from absent.

  `make check` green.

- [x] **`P10-08` · Tool `get_logs`** (D-10-4, D-10-3) `blocked:P10-03,P10-07`
  `internal/mcp/log_tools.go`, plus a catalog row. The App slug is checked against the
  installed set read from `/supervisor/info`; an unknown slug → `ErrNotFound`. Lines go
  through the scrubber and return in `untrusted_text`. The description tells the
  operator to read logs *before* restarting. The catalog count goes to 25, with §9 and
  the README moving too. CLAUDE.md rule 6 names log text as echoed data.
  **DoD:** written red first.
  1. Parity.
  2. Scrubbing per profile holds end to end.
  3. A log line carrying the real `SUPERVISOR_TOKEN` value never reaches the response.
  4. A prompt-like line appears only inside `untrusted_text`.
  5. `source=app` without `app`, or `app` without `source=app`, is a validation error.
  6. An unknown slug → not found; Supervisor absent → `unsupported`.
  7. The byte cap → `truncated`.

  `make check` green.
  **As built (2026-12-04):** `internal/mcp/log_tools.go`, `model.LogExtract`; the catalog is 25 (`get_logs`
  sits before the `analyze_*` rows). One `TextScrubber` per server, built in `withLogTools` from
  `Options.Profile` and `Secrets`; lines are scrubbed one by one so a line stays a line, and counts
  per category ride in `Scrubbed`. `lines` above 500 is refused, not clamped. The installed set comes
  from `Options.Supervisor.SupervisorInfo`; without it an app read is `unsupported`. A 403 stays an
  error (`ErrPolicyDenied`), distinct from `unsupported`. **Not done:** the registry name set (D-10-7)
  is not built, so the scrubber gets no names and a registry name passes under `mask`/`deny`, as the
  description says; F-63.

- [x] **`P10-09` · Read-only MQTT subscriber** 🧠 (D-10-5)
  `internal/mqtt/`: an MQTT 3.1.1 subset over TCP behind a `MessageReader` interface,
  with deadlines on every read.
  **DoD:** written red first, against an in-test fake broker.
  1. The set of packet types the encoder can emit equals {CONNECT, SUBSCRIBE, PINGREQ,
     DISCONNECT}; asserted by test, so a PUBLISH encoder cannot be added silently.
  2. The topic is built from the base topic plus a name. A name containing `+`, `#`,
     `/` or NUL is rejected.
  3. A retained read returns its messages and stops at the deadline.
  4. A refused CONNACK → `unsupported`, with the reason and without the password.
  5. Broker gone → `ErrUpstreamUnavailable`.
  6. A remaining-length that is oversized or malformed is rejected before allocation.
  7. Message-count and byte caps hold.
  8. `go test -race` is clean.
  9. CONNECT is asserted byte by byte: Will flag, Will QoS and Will retain are 0, clean session is 1,
     and the client id is `ha-inspector-` plus a random suffix that differs across two connections.
  10. SUBSCRIBE requests QoS 0, and its filters are exactly the three in the Design Notes table. A
      PUBLISH received at QoS > 0, or any packet type outside the decoded set, closes the connection
      as a protocol error.

  `make check` green.
  **As built (2026-12-04):** `internal/mqtt` (`client.go`, `packet.go`, `topic.go`, `errors.go`).
  `MessageReader` has two reads, one short connection each: `Devices` subscribes to `<base>/bridge/devices`
  only, `Device(name, listen)` to `<base>/<name>` and `<base>/<name>/availability`. #10's "exactly the three"
  holds as the union of the two reads, and each SUBSCRIBE carries only members of the set. Splitting the reads
  lets `P10-11` check a name against the device list before it subscribes to the name's topics, and keeps the
  large `bridge/devices` payload out of the per-device byte budget. Messages carry a `Kind`, so no caller parses
  topics. Encoding goes through `frame`, which refuses types outside `encodable`. A source test checks every
  `frame`/`writePacket` call site and allows `conn.Write` only in `writePacket`. `*Client`'s method set is
  pinned to `{Device, Devices}`. Errors wrap the `internal/ha` sentinels the MCP layer already classifies:
  `ErrRefused` is unsupported, `ErrProtocol` is unexpected-message, `ErrPacketTooLarge` is response-too-large.
  CONNACK code 3 (service unavailable) is transient, so it maps to upstream-unavailable, not a refusal.
  A retained read stops at `RetainedWait` after SUBACK, or earlier once every topic has delivered its retained
  message. A packet cut off at the window's end marks the read `Truncated`. PINGREQ goes out at half the
  keep-alive. The caps (`MaxMessages` 100, `MaxReadBytes` 2 MiB, `MaxListen` 60 s, `RetainedWait` 1 s) are
  starting values for `P10-12` to measure. Nothing in `cmd/server` uses the package yet (`P10-10`, `P10-11`).

- [x] **`P10-10` · Broker options and install docs** (D-10-8) `blocked:P10-09`
  The App schema gains the D-10-8 options, loaded once with the password held in memory
  only. The install docs gain a section on creating a Mosquitto user with
  `topic read <base>/#` and nothing else.
  **DoD:** written red first.
  1. Options unset → MQTT disabled; the reason is available to the tool.
  2. A base topic with a wildcard → configuration error at start.
  3. The password never appears in any log line at any level (captured slog).
  4. The docs section exists.

  `make check` green.
  **As built (2026-12-04):** `cmd/server/mqttconfig.go`: `loadMQTT` returns `mqttSettings`; no `mqtt_host` is disabled
  with `disabledReason` (the text `P10-11` answers `unsupported` with), a wildcard base topic or bad port refuses start,
  a password needs a username. The options file wins over `HA_INSPECTOR_MQTT_*` env, as D-08-9. The password joins the
  log-redaction secrets; the startup line shows address and base topic only. `addon/config.yaml` schema: optional
  `str?`/`port?`/`password?`, no defaults. `docs/INSTALL.md` §5. The client is built but not yet passed to `mcp.Options`.

- [x] **`P10-11` · Tool `get_mqtt_messages`** (D-10-4, D-10-3, D-10-5, D-10-9) `blocked:P10-02,P10-03,P10-10,P10-13`
  `internal/mcp/mqtt_tools.go`, plus a catalog row. `device` is checked against the
  friendly names in retained `<base>/bridge/devices`; an unknown one → `ErrNotFound`.
  The retained read comes first; `listen_seconds > 0` adds a bounded live window.
  Payloads go through the scrubber, with `P10-13`'s registry name set, and return as
  `untrusted_text`. The catalog count
  goes to 26, with §9 and the README moving too. CLAUDE.md rule 6 names MQTT payloads.
  **DoD:** written red first.
  1. Parity, including that no topic or pattern parameter exists.
  2. An unknown device → not found.
  3. MQTT unconfigured → `unsupported` with D-10-8's reason, not an empty list.
  4. No retained message → an explicit "none retained", distinct from "could not
     check".
  5. The `listen_seconds` cap holds.
  6. Scrubbing per profile holds, registry names included (D-10-9's fail-closed rule).
  7. The byte cap → `truncated`.

  `make check` green.
  **As built (2026-12-04):** `internal/mcp/mqtt_tools.go`, `model.MQTTExtract`; the catalog is 26 (the row sits before
  the `analyze_*` rows). `Options` gains `MQTT` and `MQTTDisabledReason`; the row is bound when either is set, and
  `cmd/server` always sets the reason when MQTT is off, so a disabled broker answers `unsupported`, never "not
  implemented". The name is checked against the retained `bridge/devices` (one connection), then `Device` reads its
  topics (a second): an unknown name is `ErrNotFound` with no subscription, an unpublished list is `unsupported`. A
  name containing `/` is `unsupported` with `ErrInvalidDeviceName`'s reason; `+`, `#`, NUL, control characters and
  over 1 KiB are validation errors. `listen_seconds` above 60 is refused, not clamped. Topics and the device name are
  not returned, only `kind` (`state`/`availability`), since the topic carries the friendly name. One scrubber and the
  per-call registry classifier as `get_logs`. `none_retained` is true when no retained state or availability message
  came back.

- [x] **`P10-12` · Observe on the Pi, measure, ship v1.2** `live-verify` `blocked:P10-05,P10-08,P10-11,P10-13`
  Deploy with `manager` and the broker user, and record what Supervisor shows for the
  App's security rating. Re-run an F-58-shaped question (a dashboard button disagreeing
  with a light) and record whether the answer cites dashboard config, a Zigbee2MQTT log
  line and an MQTT message. Measure bytes and latency per tool under all three profiles.
  Set caps and budget classes as constants citing the note. Bump `addon/config.yaml` to
  `1.2.0`, with the README drift test following.
  **DoD:** `docs/research/2026-12-xx-extended-read-on-pi.md` exists with measured sizes,
  ids withheld. Caps and budget classes cite it. All three tools return non-empty
  evidence under `allow` and the masked form under `deny`. `make check` green.
  **Done 2026-12-04:** note `docs/research/2026-12-04-extended-read-on-pi.md`; D-10-11 and
  F-67 (30 s window, `ClassLiveRead`); F-62 re-triaged (stays `defer`); version `1.2.0`;
  findings F-68…F-72 filed. Not run: a dashboard with template text under `allow`.

- [x] **`P10-13` · Registry name set for the text scrubber** (D-10-7, D-10-9) — F-63, F-61
  New `internal/mcp/names.go` builds the set (D-10-9). `policy.NewTextClassifier` gains the
  floor. `get_logs` builds a classifier per request and passes it to `Scrub`, and its
  description now states plainly that registry-known names are masked under `mask`/`deny`.
  `get_dashboard` is untouched: its model holds no free text, and templates ship only under
  `allow`, where names pass anyway (D-10-6, D-09-6).
  **DoD:** written red first.
  1. Under `mask` and `deny`, a log line carrying a device, an entity, an area and a person
     name comes back with each one tokenized. Under `allow` it is unchanged, and the fake
     readers record no call.
  2. The set is built per call: a fake device renamed between two calls has its new name
     masked on the second.
  3. Under `mask`/`deny`, a failing reader → `ErrUpstreamUnavailable`, and no line text is
     in the result.
  4. Floor: names `1`, `12` and `a` are dropped, so `retry 1 of 3` passes. `TV` and a
     two-rune CJK name are still masked.
  5. A name made of regex metacharacters or prompt-like text matches literally, as data.
  6. A one-character secret is still stripped (rule 4; no floor for secrets).

  `make check` green.

- [x] **`P10-14` · Commit-identity checks in the hook and CI; a missing hook fails `make check`** (D-10-10) — F-59
  New `githooks/check-identity`; changes to `githooks/pre-commit`, to the
  `.github/workflows/ci.yml` `secrets` job (full-depth checkout for the range) and to the
  `Makefile`'s `check`. No Go code. CLAUDE.md's secret-scanning section names both new
  checks and the `make check` guard. This is repository hygiene, not read surface. It sits
  in this phase because this phase is the open one.
  **DoD:**
  1. A shell test, run by `make check`: `x@users.noreply.github.com` and
     `noreply@github.com` pass. `a@example.com`, `noreply@github.com.example.io` and
     `users.noreply.github.com@example.io` fail. The failure message names the field and
     never the address.
  2. In a scratch repository, the pre-commit hook refuses a commit whose author email is
     outside the allowed set, and likewise one whose committer email is.
  3. The script takes a rev range. CI passes `base..head` on a PR and `before..after` on a
     push; when `before` is all zeros (a new branch), CI passes the commits not reachable
     from `origin/main`. The scratch-repository test covers both range forms.
  4. Run over `main`'s whole history, the script passes. If it does not, the F-59
     history rewrite has not landed: report that and do not work around it.
  5. `make check` fails, with a one-line fix hint, when `core.hooksPath` is not
     `githooks`, and passes with `CI=true`.

  `make check` green.

- [x] **`P10-15` · `get_logs` unsupported answers pass the output schema** (D-10-4) — F-65
  Fix in `internal/mcp/log_tools.go`, the defect's site: `unsupportedLog` sets `Scrubbed`
  to an empty map, as `unsupportedMQTT` does, with the same why-comment. The test goes
  through the real server (the in-memory transport `server_test.go` uses), because
  `P10-08`'s direct `getLogs` call is what hid the defect. Scope: `get_logs` only. At
  planning, the other map-typed output fields were checked: history and MQTT already
  substitute `{}`, `optObject` gives repairs `{}`, and `Measurements` is set by analysis
  code. Another instance found while building this is a finding, not part of this box.
  **DoD:** written red first, through the server.
  1. A core log reader returning `ErrUpstreamUnavailable` → not `IsError`. The structured
     content has `unsupported: true`, a non-empty reason and `scrubbed: {}`.
  2. `source=app` with no Supervisor reader wired → the same shape.
  3. `P10-08`'s 403 → `ErrPolicyDenied` and unknown slug → not found stay errors, not
     `unsupported` (CLAUDE.md: absent, cannot check and refused stay distinct).

  `make check` green.

<!-- 2026-12-04 `plan` for F-66, F-68, F-69. Each finding rests on a fact nobody has
     observed, so each chain opens with a verify box; the boxes after it follow that note. -->

- [x] **`P10-16` · Verify Zigbee2MQTT's friendly-name rules and the topics under its base** — F-69
  Evidence only, no code. This is the fact `P10-17` decides on. Read it from Zigbee2MQTT's source,
  pinned to the version the Pi runs (`list_apps` gives the version, not the name). Answer each
  question with a source link, or mark it unanswered:
  1. What does Zigbee2MQTT's friendly-name validation refuse? (`/` at the start or end, `//`,
     `+`, `#`, NUL, a trailing `/<digits>`, reserved words.)
  2. For a name with `/`, are state and availability published at `<base>/<name>` and
     `<base>/<name>/availability`, with each `/` making a topic level?
  3. Which `<base>/…` topics does Zigbee2MQTT publish itself (`bridge/*`, `<name>/set`,
     `<name>/get`, groups)? Does it refuse a device name that equals one of them, or would
     collide with one?
  4. Does any retained topic under the base carry a credential, such as `bridge/info`'s
     `network_key` or the MQTT password, in the pinned version?

  **DoD:** `docs/research/2026-12-xx-z2m-friendly-names.md` exists. Every claim names its
  source (file and commit) and says whether it was read in source or seen on the Pi. No real
  device name is in it. A question the source does not answer is marked unanswered, not
  inferred.

- [x] **`P10-17` · Security review: device names with `/` (D-10-12)** 🧠 — F-69
  This is the new review the allow/deny table asks for: `P10-01` set the device-name grammar
  to refuse `/`. Decide on the `P10-16` note. Record D-10-12 in **Decisions** with its
  rationale and the alternative it rejects. The candidates are:
  - **(a) Widen.** Accept a name only if it exactly equals a name in `bridge/devices` (as
    now), every level is non-empty, no level holds `+`, `#` or NUL, and the topics built from
    it cannot land on a topic Zigbee2MQTT publishes itself (point 3 of the note).
  - **(b) Keep the refusal**, and make the `unsupported` reason say why and what the owner
    can do (rename the device in Zigbee2MQTT).

  If the decision is (a), amend the **MQTT device name** grammar in *Allow/deny lists* and
  the architecture doc's §4 MQTT row (ADR-014). If it is (b), say there that the grammar
  stands. Either way, rewrite `P10-18`'s DoD to match before closing.
  **DoD:** D-10-12 is recorded with what it rejects. The grammar is amended or explicitly
  confirmed. `P10-18`'s DoD matches the decision. No code.

- [x] **`P10-18` · `get_mqtt_messages` applies D-10-12** — F-69
  D-10-12 decided (a), widen. Rules 2 and 3 (grammar, reserved levels) go into one exported
  function in `internal/mqtt/topic.go` (`ValidateDeviceName`). `deviceSubscriptions` calls it,
  so the lock stays with the package that builds and emits the topic (P10-01's MQTT table).
  `getMQTTMessages` calls it too, before the broker is contacted, in place of today's early
  `/` check. One function, two callers, no second copy of the grammar. Rule 4 (overlap with
  another listed device) goes in `deviceListed` in `internal/mcp/mqtt_tools.go`, in the same
  pass over `bridge/devices` as the membership check. `ErrInvalidDeviceName` is split or
  reworded so that each failed rule has its own reason. Every reason says renaming the device
  in Zigbee2MQTT makes it readable, and none echoes the name. The comment in
  `validateMQTTInput`, the catalog description, and the architecture doc §9 row follow.
  **DoD:** written red first. The `mcp` cases go through the server.
  1. A fake broker lists `a/b`. A read for `a/b` sends exactly two device filters,
     `<base>/a/b` and `<base>/a/b/availability`, and returns their messages.
  2. Grammar and reserved levels: `a//b`, `/a`, `a/`, `bridge`, `bridge/x`, `Bridge/x`,
     `x/set`, `x/get/y`, `x/SET`, `x/availability` → `unsupported`, with a reason that names
     the rule and does not contain the name. The broker is never contacted (the fake records
     no connection). `set/x` and `get` (a first level only) are accepted by the grammar.
  3. Overlap: the list holds `a` and `a/b`, and a read for `a/b` → `unsupported`. The list holds
     `x` and `x/availability`, and a read for `x` → `unsupported`. In both cases only the
     `bridge/devices` filter was sent.
  4. A grammar-valid `/` name that is not in `bridge/devices` → `ErrNotFound`. Only the
     `bridge/devices` filter was sent.
  5. `internal/mqtt` unit test: `deviceSubscriptions` refuses each rule-2/3 case from #2 on its
     own, without the `mcp` layer, so the lock holds for any caller.
  6. `P10-09` #2 (the exact filter set) still passes, amended only for the multi-level names
     D-10-12 allows.

  `make check` green.

- [x] **`P10-19` · Verify the `custom:button-card` shapes behind `entities: null`** — F-68
  Evidence only, no code. It needs the owner at the Pi; do it in the same sitting as
  `P10-21`. Take the shape from two places. First, button-card's own docs, pinned to the
  installed version: which keys can name an entity (`entity`, `template` resolving through
  the dashboard's `button_card_templates`, `[[[ … ]]]` JavaScript templates, `variables`,
  `custom_fields` with nested cards, `triggers_update`). Second, the default dashboard's raw
  configuration editor, opened by the owner. Count the button-cards that map to
  `entities: null` by class: no entity at all · `entity` as a JavaScript template · entity
  inherited from a `template` · entity inside `variables` or `custom_fields` · other.
  **Done 2026-12-04:** `docs/research/2026-12-04-button-card-shapes.md`.
  **DoD:** `docs/research/2026-12-xx-button-card-shapes.md` gives the classes with counts
  and one synthetic example of each. No real id or name is in it. Each class is marked
  observed, or documented only.

- [ ] **`P10-20` · Lovelace mapper: entities wherever a card names one, popups as children** (D-10-14 rules 1–2) — F-74, F-75
  Re-planned 2026-12-04. The draft resolved template-inherited entities, a class that `P10-19` observed zero
  times (F-75); that draft is superseded and not to be built. The home is `internal/ha/lovelace/map.go`.
  `walker.scan` learns which card it is scanning for when it is called from `walker.card`. Under that card it
  routes the four entity keys of rule 1 to `walker.entity`/`walker.entityList`, and it walks a `card`/`cards`
  key as `Children` through `walker.cards(…, depth+1)`, so `maxCardDepth` and `maxCards` bound it. View-level
  and section-level scans are unchanged. No model change and no response field: this box only fills fields
  that already exist.
  **DoD:** written red first. Every fixture is synthetic and named for the class it stands for.
  1. `triggers_update: [a.x, b.y]` puts both ids on the card. `triggers_update: all` and a non-id string add
     nothing, and are counted in `Withheld`.
  2. Action entity keys: `tap_action: {action: more-info, entity: a.x}`, a `hold_action.target.entity_id`
     given as a string and as a list, and `service_data.entity_id` each put their ids on the card.
  3. Popups and nested cards: a `card` under `tap_action.…` (several levels down), a `cards` list under
     browser_mod-shaped `tap_action.browser_mod.data.content`, and `custom_fields.f.card` are each mapped as
     `Children` of the card, with their own types and entities. `CardCount` counts them.
  4. A popup's root card under a non-`card` key (`popup: {type: …, entity: a.x}`) puts `a.x` on the parent card
     and adds no child.
  5. Bounds hold: a nested chain deeper than `maxCardDepth`, or more cards than `maxCards`, sets `Truncated`.
     So does an entity key below `maxScanDepth`. More than `maxEntitiesPerCard` ids on one card sets
     `Truncated`. Nothing hangs and nothing panics.
  6. P10-04 #2 still holds on the new fixtures: no fixture's free text appears in the output (marshal and
     search).
  7. Through `getDashboard` under `deny`, a PRIVATE id found only inside a popup is masked and counted in
     `IdsWithheld`, exactly like a top-level one.
  8. Existing `lovelace` and `get_dashboard` tests pass, changed only where a fixture already carried one of
     these keys.

  `make check` green.

- [ ] **`P10-24` · Lovelace: "could not map" told apart from "none"** (D-10-14 rules 3–5) `blocked:P10-20` — F-68, F-76
  The home is `internal/ha/lovelace/map.go` (`walker.card`, `walker.text`) and `internal/model/dashboard.go`.
  `DashboardCard` gains `Unresolved []string`, and `Dashboard` gains `UnresolvedCards int`. The vocabulary
  (`javascript`, `jinja`, `template_ref`) is a set of named constants in `model`. `walker.text` recognises a
  string that is `[[[ … ]]]` once trimmed as a template (D-10-6). `dashboardPrivacy.cards`/`entities` in
  `internal/mcp/dashboard_tools.go` keep an empty `Entities` as `[]` and copy `Unresolved`. Both are additive
  response fields, so this box sets the minor bump that `P10-23` applies. The output type stays `any`, because
  the card is recursive and there is no output schema to update. The catalog description of `get_dashboard` and
  the architecture doc §9 row say that a card's `Unresolved` means it may name entities that are not listed.
  **DoD:** written red first, through the server where it says so. Fixtures are synthetic and follow
  `P10-19`'s classes.
  1. Through the server: a card with no entity key and no marker serializes `"Entities":[]` and no
     `Unresolved`, under each of the three profiles.
  2. A card whose `variables` holds `[[[ return states['a.x'] ]]]` carries `Unresolved: ["javascript"]` and
     no entity from that text. Under `allow` the text is in `Templates`. Under `mask` and `deny` it is absent and
     counted in `TemplatesWithheld` (D-10-6, D-09-6).
  3. `template: footer` gives `["template_ref"]`. A `{{ … }}` string gives `["jinja"]`. A card with all three
     gives `["javascript", "jinja", "template_ref"]`, sorted, once each. A marker found inside a child stays on
     the child.
  4. `UnresolvedCards` equals the number of cards with a non-empty marker, nested cards included.
  5. A well-formed fixture full of templates leaves `Partial` false.
  6. Every marker value belongs to the closed vocabulary (asserted over all fixtures), so no HA text can reach
     it.
  7. `P10-19`'s classes map as expected: plain `entity` → its id; `triggers_update` with `template` → its ids
     plus `template_ref`; `states['…']` in `variables` with `template` → `[]` plus `javascript` and
     `template_ref`; a navigation button with no template → `[]` and no marker.

  `make check` green.

- [x] **`P10-21` · Verify how the Mosquitto App applies a custom ACL** — F-66
  Evidence only, no tree change beyond the note. The owner asked for this as its own task
  (F-66). Part one, from the Mosquitto App's docs and source, pinned to the Pi's version:
  - how `customize` and `acl_file` are included;
  - whether an ACL file denies clients it does not list;
  - how the App's own users (`homeassistant`, `addons`) and its `logins` are treated (a
    superuser bypass, or ACL-bound).

  Part two, on the Pi, by the owner, with a backup of the Mosquitto App's options taken first:
  - apply an ACL for the inspector login alone;
  - Home Assistant's MQTT integration and Zigbee2MQTT stay connected, and a device toggled
    by hand reaches HA;
  - `get_mqtt_messages` still reads;
  - a publish made with the inspector login never reaches a second client subscribed to that
    topic (MQTT 3.1.1 drops an unauthorised publish silently, so absence is the observation).

  Write the rollback down before the change is applied.
  **DoD:** `docs/research/2026-12-xx-mosquitto-acl.md` exists. Each claim is marked source or
  observed. The rollback steps are in it, and so is the exact ACL text applied. No credential
  is in it.

- [ ] **`P10-22` · `INSTALL.md` §5: no ACL, and why** (D-10-13) — F-66
  `docs/INSTALL.md` §5 step 1 loses the ACL block and the "cannot publish" sentence. It says: create a
  login for this App only; the Mosquitto App grants every login every topic, so read-only is enforced by this binary
  having no publish code, not by the broker (D-10-13, note `docs/research/2026-12-04-mosquitto-acl.md`). Nothing
  else in §5 changes. Any other doc line that promises a broker ACL (grep `ACL`) is corrected to match.
  **DoD:** `grep -n -i 'acl' docs/INSTALL.md` finds only the honest statement; the test of `P10-10` #4 (if it asserts the
  ACL text) is adjusted to the new wording. `make check` green.

- [ ] **`P10-23` · Observe on the Pi and set the version** `live-verify` `blocked:P10-20,P10-22,P10-24`
  Deploy the build. Record:
  - what `get_mqtt_messages` answers for the device whose name has `/`, as D-10-12 says it
    should;
  - for `get_dashboard` on the default dashboard: how many button-cards have entities, how many carry each
    `Unresolved` token, and how many have neither, against `P10-19`'s counts; and how many button-cards are
    mapped as popup children, against the note's 33 (D-10-14 rule 2: `!include` arrives expanded);
  - that `get_mqtt_messages` still reads with the login as §5 now describes it (no ACL, D-10-13).

  Set `addon/config.yaml` to `1.3.0`, because `P10-24` adds response fields, which is a
  minor change. If `P10-24` closed without them, set `1.2.1`. The README drift test follows.
  **DoD:** the findings are appended to `docs/research/2026-12-04-extended-read-on-pi.md`,
  ids withheld. The observed answers match D-10-12, D-10-14 and the DoDs of `P10-20` and `P10-24`.
  Version set. If the popup count falls well short of 33, file a finding; do not widen the mapper here.
  `make check` green.

## Phase Definition of Done

- Each source above is readable through a typed, bounded, audited tool; none takes a
  route, path, topic or query.
- A test asserts the deny set, including `supervisor/api`, is unchanged and still
  refused independently of the new readers.
- A test asserts every write-capable path the `manager` role grants is refused before
  transmission (`P10-06`).
- Redaction tests cover tokens, passwords, addresses and personal names in dashboard
  configs and logs; truncation and `unsupported` are explicit in responses.
- The MQTT credential is read-only and topic-scoped, the binary contains no PUBLISH
  encoder, and the install docs say how to create the credential.
- The Observer's write-incapability is provably unchanged.
- `make check` is green.
