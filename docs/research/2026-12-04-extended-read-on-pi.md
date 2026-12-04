# Extended read on the Pi — measurements for P10-12 (2026-12-04)

The deliverable of `P10-12`. Ids, device names and entity ids are withheld on purpose
(CLAUDE.md, secret-scanning rule): "an idle strip", "the kitchen switch" and so on.

## Setup

- App `1.2.0-rc1` on a Raspberry Pi (HAOS), Supervisor rating 7, `hassio_role: manager`,
  AppArmor on. MQTT through a dedicated broker login without an ACL (F-66).
- One client (Claude Code over HTTP, bearer secret), one call at a time unless noted.
- **Wall time and bytes are the App's own audit line** (`duration_ms`, `result_bytes`), taken
  from the App's Log tab. The audit line is logged at INFO, so `log_level: debug` was never
  needed for it. CPU and memory on the Pi were **not** measured.
- One Zigbee2MQTT device with a plain name (the idle strip), one dashboard (the default one),
  one App log (Zigbee2MQTT, 100 lines requested; the Supervisor returned fewer lines than that).

## Per tool and per profile

| tool | `mask` | `allow` | `deny` |
|---|---|---|---|
| `get_dashboard` (default) | 9,040 B · 28 ms | 9,040 B · 66 ms | 9,024 B · 70 ms |
| `get_logs` (App, 100 lines) | 21,430 B · 157 ms | 20,390 B · 41 ms | 21,430 B · 169 ms |
| `get_mqtt_messages`, `listen_seconds` 0 | 444 B · 1,035–1,471 ms | – | 444 B · 1,024 ms |
| `get_mqtt_messages`, window 8 s, idle | 444 B · 8,451 ms | 444 B · 8,021 ms | – |
| `get_mqtt_messages`, window 8 s, 2–4 messages | 2,896 B · 8,470 ms | 1,556–2,670 B · 8,021–8,353 ms | 2,896 B · 8,464 ms |
| `get_entity` | 1,456–1,562 B · 94–201 ms | 1,520 B · 224 ms | 1,520 B · 210 ms |
| `get_entity_history` (2 h) | 1,682–2,444 B · 18–55 ms | – | – |
| `list_apps` | ~2,737 B · 8–9 ms | – | – |
| `list_entities` (lights) | 1,488 B · 96–214 ms | – | – |

Reading it:

- Everything except the MQTT window is far inside the normal class (512 KiB, 10 s). The
  largest response of all is the 100-line log at ~21 KB.
- `get_logs` is smaller under `allow` (no `[masked:…]` tokens, which are longer than most
  names) and faster (no registry name set to build). Under `mask`/`deny` it costs 2–5 reads of
  the registry per call (`ha_requests` 4–5).
- A live MQTT message costs ~600 B, and one switch change produced 2–4 messages.
- The slash-name `unsupported` answer costs 0 ms, 0 requests and 704 B and is audited as a
  success.
- `ha_requests` for `get_mqtt_messages` reads 0, 1 or 3 for similar calls: the counter is not
  a reliable measure for this tool.

## F-67 — the live window against the deadline

`get_mqtt_messages` was a normal read (deadline 10 s) that accepted a live window of up to
60 s.

| `listen_seconds` | `duration_ms` | result |
|---|---|---|
| 0 | 1,035–1,471 | ok |
| 5 | 5,023–5,024 | ok |
| 8 | 8,021–8,470 | ok |
| 10 | 10,002 | `ha: caller deadline exceeded: mqtt read` |

A window of N s took N + 0.02…0.45 s; N = 10 hit the deadline exactly, so anything above
about 9 s could never finish. **Owner's decision (2026-12-04): a window of up to 30 s**, because
a person triggering a device by hand cannot be synchronised with a call that lasts 8 s.
Implemented as a third budget class, `live_read`: the normal read's limits with a 40 s
deadline (30 s window + 5 s handshake + 1 s retained wait at their worst, 4 s spare). The HTTP
write timeout now derives from the longest class deadline. The 30 s window itself is a cap
by decision, not a measured limit: no call longer than 10 s was run on the Pi.

## Behaviour by profile

- `get_dashboard`: identical structure under all three. Under `deny` two person ids became
  `"withheld"` (`IdsWithheld: 2`). `Templates` stayed null under `allow` for this dashboard:
  the mapper found no template text in it, so the `allow`-only template path was **not**
  exercised by this run.
- `get_logs`: `allow` returns names and addresses as they are; `mask` and `deny` returned the
  same masked text (21 IEEE addresses and 25 registry names in 100 lines).
- `get_mqtt_messages`: under `mask` and `deny` the JSON key `linkquality` was replaced by a
  registry-name token because the registry holds an entity named like it; under `allow` the key
  is intact. Over-masking only, no leak (F-70).
- `get_entity`: device, area and entity names were returned in the clear under all three
  profiles. Not judged here against the design; recorded as an observation.

## Calls that failed

- A fourth concurrent call returned `Error POSTing to endpoint: busy` and was **not** audited
  (rejected before the audit record). It passed when repeated alone. This is the text of the
  "busy" answers from the first run, which were not captured then.
- The three failures of that first run were not captured and could not be reproduced.

## F-58-shaped question

"A dashboard button disagrees with a light": the default dashboard names several `light.*`
entities (cards with `custom:button-card`); `list_entities` for the light domain returns one
light, and `get_entity` on a dashboard-named light answers `ha: not found`. So the dashboard
cites entities the registry does not hold, which `get_dashboard` plus `get_entity` shows
directly. The Zigbee2MQTT log carries a run of `SRSP - AF - dataRequest after 6000ms` failures
for several devices within ten minutes, ending in a failed stop and a restart of that App, and
`get_mqtt_messages` shows the device's live state and a change when it is toggled. An answer
can cite all three kinds of evidence. Three limits on that: many `custom:button-card` entries
come back with `entities: null` (F-68), names containing `/` cannot be read over MQTT (F-69),
and log timestamps mix UTC (App lines) with local time (Zigbee2MQTT lines) without a zone
(F-71).

## Caps and classes set from this note

| setting | value | source |
|---|---|---|
| `mqtt.MaxListen` / `MaxMQTTListenSeconds` | 30 s | owner's decision, window of N s costs N + ≤0.45 s |
| `policy.ClassLiveRead` deadline | 40 s | 30 s + 5 s handshake + 1 s retained, 4 s spare |
| other classes | unchanged | every other call stayed within 21 KB and 250 ms |

## Not measured

CPU and memory of the Pi under these calls; any call above 10 s (the 30 s window is a cap by
decision); a dashboard with template text under `allow`; a second client; `get_logs` for
Core, Supervisor or the host; larger logs (the 500-line maximum).

## P10-23 — the fixes observed on the Pi (2026-12-04)

App `1.2.0` (built after `P10-20`, `P10-24`, `P10-22`), privacy profile `deny` (the App's start line says so; I first wrote "default"). Ids and names withheld.
Counts below are read by hand from one `get_dashboard` answer (the default dashboard) and are
approximate to ±1.

- **Device name with `/` (D-10-12).** `get_mqtt_messages` for an air-conditioner door sensor whose
  name contains `/` now answers `Unsupported: false`, `Source: zigbee2mqtt_broker`, `none_retained: true`
  (retained only, and with a 5 s live window); before it was `unsupported`. A plain-name device answers
  the same way. The sensor sent nothing in the window, so no message body was observed for the slash name.
- **No ACL (D-10-13).** The login without an ACL reads as §5 describes it: both reads above succeeded.
- **Dashboard.** 139 cards counted, 69 `UnresolvedCards`, `Truncated: true`, 13 ids and 33 templates withheld.
  63 button-cards were visible: ~53 carry entities, ~10 have none. Tokens: `template_ref` on 62,
  `javascript` on ~18 (one card has `javascript` alone), `jinja` only on non-button cards (`entities`,
  `glance`). **No button-card has neither entities nor a token.** `entities` is `[]`, never `null`.
  Against `P10-19`'s six entity-less cards: none is a bare `null` any more; the entity-less ones are
  marked (`template_ref` or `javascript`).
- **Popups.** ~28 button-cards are mapped as children of another card (the note counted 33 under
  `tap_action`). That is not "well short"; no finding filed.
- **Not checked:** why `Truncated: true` on a 139-card dashboard; message bodies for the slash name.

Result: matches D-10-12, D-10-14 and the DoDs of `P10-20` and `P10-24`.
