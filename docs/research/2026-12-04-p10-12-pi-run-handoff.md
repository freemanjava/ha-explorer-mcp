# P10-12 — state of the Pi run, for the next session (2026-12-04)

Working note, not the DoD deliverable. The deliverable is still
`docs/research/2026-12-xx-extended-read-on-pi.md`, written from the measurements this note
says are missing. Ids, device names and entity ids are withheld on purpose (CLAUDE.md,
secret-scanning rule): refer to them as "the kitchen switch", "an idle strip" and so on.

## Where things stand

- `main` carries `version: "1.2.0-rc1"` (`addon/config.yaml`, README Status), merged by
  accident from `feat/P10-12` as PR #98. The `Release App image` workflow was run manually on
  `main`, so the `1.2.0-rc1` images (aarch64, amd64) exist in GHCR. No git tag was created.
  `v1.1.0` is untouched. Do not tag `v1.2.0` until `P10-12` closes.
- The App runs `1.2.0-rc1` on the Pi. Supervisor rating **7**, badges Home Assistant,
  **Manager**, AppArmor on. Auto update off (leave it).
- Profile is `mask`. `log_level` was set to `debug` by the owner, but **no per-call log line
  has been seen yet**, so it is unconfirmed that the setting took effect or that the audit
  record is logged at that level.
- MQTT is `configured` (`core-mosquitto:1883`, base topic `zigbee2mqtt`) with a dedicated
  broker login. It has **no ACL** (owner decision 2026-12-04, F-66): read-only rests on the
  binary having no PUBLISH encoder (D-10-4).
- The owner's Claude Code has the server registered as `ha-inspector-pi` (HTTP, bearer secret).
  The old `ha-inspector` entry runs an older build and must stay removed during measuring.

## Side trips already resolved (do not redo)

- Store reload was blocked: Supervisor was 2026.11.0, latest 2026.12.0. `ha supervisor update`
  failed with `403 denied` pulling Supervisor's own image from `ghcr.io`. The registries page
  showed none configured; the update then worked. The GHCR credential for our private image was
  re-added afterwards (INSTALL.md step 1). Cause of the 403 was not established.
- Mosquitto restart for the new login made the Zigbee2MQTT bridge `Unavailable` for ten
  seconds (16:51:50–16:52:00 local) and produced `ENOTFOUND core-mosquitto` lines in its log.
  The bridge is `Connected` and stable. These lines are not a current fault.
- Log timestamps differ: App lines are UTC, Zigbee2MQTT log lines and the HA UI are local
  (UTC+2). An agent misread this twice; state it in prompts.
- The kitchen switch's history has unavailable periods at 14:14, 14:25 and 14:51 UTC and two
  1.5 s on/off pulses at 14:52:38 and 15:09:24 UTC. They match the Supervisor update, the
  Zigbee2MQTT restart, the Mosquitto restart and the owner's own toggles. They are not a fault
  and the "button disagrees with the light" question is **out of scope for P10-12**: the task
  measures tools, it does not need to explain that mismatch.

## Observed so far (all under `mask`, `1.2.0-rc1`)

| tool | call | result |
|---|---|---|
| `get_dashboard` | default dashboard | ok; `truncated: true`, 55 cards shown, 326 withheld; titles/names withheld; `custom:button-card` entries come back with `entities: null`; four frontend resources listed |
| `get_logs` | Zigbee2MQTT App slug | ok; real lines, registry names masked as `[masked:registry_name_…]`; log text timestamps are local time |
| `get_mqtt_messages` | name containing `/` | `unsupported` with `ErrInvalidDeviceName`'s reason, before any subscription (by design, D-10 phase notes) |
| `get_mqtt_messages` | idle device, `listen_seconds` 0 and 5 | ok; `messages: []`, `none_retained: true`, no error: the broker holds no retained state and the device published nothing |
| `get_mqtt_messages` | idle device, `listen_seconds` 10 | error `ha: caller deadline exceeded: mqtt read` (see F-67) |
| `list_apps` | – | ok; Zigbee2MQTT and Mosquitto started |
| `get_entity`, `get_entity_history` | a switch entity, 2 h | ok; plausible states and timings |
| `list_entities` | lights | returned a single entity although the dashboard names many; **unexplained**, probably seen through the old server and a cache — recheck |
| several | first run | 3 of 9 calls failed and two were reported as "busy"; **error text not captured** |

## Code facts read this session

- `get_mqtt_messages` is `ClassNormalRead` (`internal/mcp/catalog.go:99`), deadline 10 s
  (`internal/policy/budget.go:76`). The live window is accepted up to
  `MaxMQTTListenSeconds` = 60 and runs after a separate connection for the device-list check,
  so any window of about 9 s or more cannot finish: F-67. Fix choices: lower the cap below the
  deadline, or give the tool its own deadline. `P10-12` sets budget classes, so this is its
  decision to take.
- A name containing `/` is `unsupported` by design; Zigbee2MQTT allows such names, so the
  tool cannot read those devices. Worth a finding when closing.

## Still to do for `P10-12` (in this order)

1. **Owner:** make sure only `ha-inspector-pi` is registered (`claude mcp remove ha-inspector`),
   start a **new Claude Code session in this repo**, and check the tools appear as
   `mcp__ha-inspector-pi__*`. The agent then runs the calls itself; the owner only switches
   profiles and pastes App logs.
2. **Confirm F-67:** `get_mqtt_messages` on a device that publishes during the window
   (owner toggles it) at `listen_seconds` 8 (expect ok) and 10 (expect the deadline error).
3. **Per tool and per profile** (`mask` now, then `allow`, then `deny`; the owner changes
   `privacy_profile` in the App configuration and restarts the App each time): call, one at a
   time, `get_dashboard`, `get_logs`, `get_mqtt_messages` (an idle-or-active device with a plain
   name) and `get_entity`/`get_entity_history`. Record per call: result size (client-side from
   the returned JSON), wall time, `truncated`/`partial`/`unsupported`, and any error verbatim.
   Per-call `result_bytes` and ms in the App's audit lines are wanted too: the owner pastes the
   App's Log tab (last ~40 lines) after each profile. If there are none, find out why before
   continuing (debug level not applied?).
4. **DoD checks:** all three new tools return non-empty evidence under `allow` and the masked
   form under `deny`; record whether an F-58-shaped answer cites dashboard config, a
   Zigbee2MQTT log line and an MQTT message (for the MQTT part use a plain-named device; the
   kitchen switch has a `/` in its Zigbee2MQTT name).
5. Capture the exact text of the earlier "busy" errors if reproducible; otherwise note that
   they were not captured.
6. **Close:** write `docs/research/2026-12-xx-extended-read-on-pi.md`; set caps and budget
   classes citing it (decide F-67); re-triage **F-62** (`::` forms masked as IPv6; its trigger
   is `P10-12`); set `addon/config.yaml` and README to `1.2.0`; `make check`; tick the box;
   advance the pointer; journal; close F-58 as the task list says. The owner merges and tags
   `v1.2.0`.

## Findings filed this session

- **F-66** (`queue-next`, scope): broker login without an ACL; verify how the Mosquitto App
  applies a custom ACL before adding one; update INSTALL.md §5 if needed.
- **F-67** (`queue-next`, defect): live MQTT window can exceed the call's deadline (above).

## Candidates to file at close (not filed yet; confirm first)

- `get_dashboard` maps `custom:button-card` with `entities: null` (entity from a template or
  nested config is not mapped).
- Zigbee2MQTT names containing `/` are `unsupported` (a limit users will hit).
- `list_entities` lights returning one entity (only if it reproduces on the new server).
- Log text keeps Zigbee2MQTT's local-time timestamps with no zone marker (agents misread it).
