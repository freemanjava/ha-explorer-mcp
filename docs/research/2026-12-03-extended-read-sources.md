# Extended-read sources on the Pi (P10-02)

**Asked:** what do Lovelace, Supervisor logs and Zigbee2MQTT topics actually answer, at what size, and can each be bounded server-side?
**Observed:** `SPIKE_EXTENDED=1 go run ./cmd/spike` (admin long-lived token) against Home Assistant `2026.11.2` on the Pi, 2026-12-03. Counts, sizes, timings only; ids, names and slugs withheld.

## Lovelace (Core WebSocket)

| command | admin | answer | bytes | time |
|---|---|---|--:|--:|
| `lovelace/dashboards/list` | OK | array of 3: `icon`, `mode`, `require_admin`, `show_in_sidebar`, `title`, `url_path` always; `id` on storage dashboards; `filename` on YAML ones | 437 | 5 ms |
| `lovelace/config` (default) | OK | object; schema key `views`, plus user/plugin-defined top-level keys | 141304 | 11 ms |
| `lovelace/config` (`url_path`) | OK | **byte-identical to the default** (see F-60) | 141304 | 9 ms |
| `lovelace/resources` | OK | array of 4: `type`, `url` | 267 | 3 ms |

- Both storage and YAML dashboards (`mode`) exist and are listed; the default dashboard is not in the list.
- One default config is 141 KB, mostly one plugin's template block: it exceeds the 128 KiB budget a normal answer has, so `P10-04` must map and bound, never pass through (D-10-6 stands).
- A view had `type`, `title`, `layout`, `cards`; cards were mostly `grid`/stack types plus one `custom:` card.
- **Not observed:** the answer for a non-admin principal; whether `url_path` selects a dashboard (F-60).

## Supervisor logs through `/api/hassio/<source>/logs` (admin token)

| source | no header | `Range: entries=:-50:50` | first byte |
|---|---|---|--:|
| `core` | 100 lines, 6228 B | **50 lines, 3082 B** | 22 ms |
| `supervisor` | 100 lines, 14614 B | **50 lines, 7075 B** | 20 ms |
| `host` | 100 lines, 11532 B | **50 lines, 5772 B** | 46 ms |
| `addons/<slug>` | 100 lines, 8500 B | **50 lines, 4250 B** | 21 ms |

- All four answer `200 text/plain`. The default answer is the **last 100 lines**, so a bound exists even with no header; `Range: entries=` is honoured server-side and halves it exactly. Total time ≤ 80 ms.
- `Accept: text/x-log` changed nothing (same bytes, same content type): not a lever.
- Line shape: `core` has few timestamp-prefixed lines (multi-line tracebacks), ANSI colour in `core` and `supervisor`, none in `host` or Apps. Longest line 186 B. A scrubber must strip ANSI before matching (P10-03).
- An earlier run measured `core` at 4.7 s time-to-first-byte once; four later runs were 22–25 ms. Treated as a cold start, one sample, not a limit.
- Through Core's proxy `GET /api/hassio/addons` answered `401` for the same token, so the App list is not obtainable this way: `P10-07` needs the slug from the Supervisor route D-10-4 names, or from the registry, not from this one.

## Zigbee2MQTT

Observed by the owner with `mosquitto_sub --retained-only -W 5` as a non-admin broker user, from the Terminal App.

- Base topic: the Zigbee2MQTT UI field is empty, i.e. the default `zigbee2mqtt`. The broker credentials are not in the App's options (Supervisor hands them over), so a probe user had to be created.
- Retained under `<base>/bridge/#`: **8 topics** — `state`, `info`, `devices`, `groups`, `extensions`, `definitions`, `converters`, `health`.
- Retained device topics (`<base>/+`): **0**. Device topics are not retained, as Zigbee2MQTT's default predicts; a device's latest state exists only on a live subscription window.
- Not measured: payload sizes of the retained topics (`devices`, `definitions` and `converters` are likely the large ones).

## What this means for the plan

- Dashboards: `P10-04` proceeds, with F-60 verified first.
- Logs: server-side bounding works, so `P10-07`'s line cap can be the `Range` bound plus a byte cap; the 4.7 s outlier argues for its deadline staying generous.
- MQTT: the premise holds. `P10-11`'s retained read yields the bridge topics and `bridge/devices` (the name set, D-10-7); device state needs `listen_seconds > 0`. The retained read must cap payload bytes per topic, since sizes are unmeasured.
- Fixtures: `test/fixtures/lovelace_*.json` and `supervisor_log_*.txt`, invented to these shapes.
