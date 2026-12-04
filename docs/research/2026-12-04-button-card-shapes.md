# `custom:button-card` shapes behind `entities: null` (P10-19, F-68)

Observed 2026-12-04 on the owner's Pi; button-card **4.1.2**, installed as a dashboard resource under
`/hacsfiles/button-card/`. No real entity id, name or file path is quoted; every example is synthetic.

## Where the cards are

- The **Home** dashboard (`lovelace-my`, UI mode): 0 `custom:button-card`. Observed from its raw configuration.
  It uses only core `button` cards.
- The **Overview** dashboard (`lovelace`, the default): **YAML mode** — `mode: yaml`, one file under `/config`.
  It has no raw editor in the UI, so the file was read by `grep` and a masking `sed` in the Terminal App.
  Observed: 38 `custom:button-card` lines, 37 `template:` lines, 11 `[[[` lines, 10 `variables:`, 0
  `custom_fields:`, 17 `!include`.
- Templates are not in the dashboard file: `button_card_templates:` is `!include_dir_merge_named` over one
  folder of 16 files. A `template:` therefore resolves through a folder the mapper never sees as a file; Core merges it
  before the config reaches the WebSocket.
- 16 further files are pulled in by `!include` under `tap_action` (popups). They hold 33 more `custom:button-card`
  lines, none counted below.

## Classes of the 38 cards in the dashboard file

| class | cards | status |
|---|--:|---|
| plain `entity: domain.id` | 32 | observed — already mapped |
| `entity` as a `[[[ … ]]]` template | 0 | observed: none |
| entity inherited from a `template` | 0 | observed for the one template the null cards use (`footer`); three templates it extends were not read |
| no `entity` key, entity ids only in `triggers_update` | 3 | observed |
| no `entity` key, entity ids only as `states['…']` literals in a `variables` template | 1 | observed |
| no `entity` key and no entity id anywhere (navigation or popup-only button) | 2 | observed |
| entity inside `custom_fields` or a nested card | 0 | observed: none (`custom_fields` appears only in a template, as label text) |

The six cards with no `entity` key are the only ones that can come back with `entities: null`. Of them, five
use `template: footer`, and that template sets no entity (observed through its own keys; `settings`, `tilt` and
`extra_styles` were not read). Which of the six the server actually returns as `null` was **not** observed:
the link from config shape to the tool's output is inferred from `internal/ha/lovelace/map.go`, which reads only
the keys `entity`, `entities`, `card` and `cards` (so not `triggers_update`, `variables`, `tap_action` or `custom_fields`).

## Synthetic examples

```yaml
# no entity at all
- type: custom:button-card
  name: Example
  tap_action: { action: navigate, navigation_path: /example }

# entity ids only in triggers_update (a template supplies the look)
- type: custom:button-card
  template: example_footer
  triggers_update: [sensor.example_a, sensor.example_b]

# entity ids only inside a variables template
- type: custom:button-card
  template: example_footer
  variables:
    notify: |
      [[[ let s = states['binary_sensor.example']; return s && s.state === 'off'; ]]]

# a popup under tap_action, with its own button-cards (not in the 38)
- type: custom:button-card
  entity: switch.example
  tap_action: { action: fire-dom-event, popup: !include popup/example.yaml }
```

## What the button-card 4.1.2 README says (documented only)

Read from the v4.1.2 README on GitHub; the page was truncated, so items marked † rest on a summary of the unread
remainder and were not checked verbatim.

- `entity` may be a `[[[ ]]]` template, evaluated once at load.
- `triggers_update` is a list of entity ids or `all`, and may also be a template. The card's own entity is added
  to it by default.
- `variables` are templates evaluated in alphabetical order †.
- `custom_fields` can hold a nested card under a `card` key; its templates evaluate in the parent's context unless
  `do_not_eval` is set †.
- `template` accepts a string or a list; templates merge in order with the local config last †. The README does not
  say that a template may set `entity` — this is inferred from its examples †.
- Other keys that carry entity ids: action `data` / `service_data` / `target`, and `states['…']` inside any template.

## Reading for the next boxes

- Under F-68 the owner's real null cards are not "entity inherited from a template". They name entities in
  `triggers_update` and in JavaScript, or name none. Resolving a template-inherited entity (the draft of
  `P10-20`) would change nothing on this install.
- "Could not map" versus "none" does matter: the three `triggers_update` cards and the one `states['…']` card name
  entities the mapper cannot read, and the two plain navigation cards name none. `null` collapses the two.
- A second gap, outside F-68: the 33 button-cards in the popup files hang under `tap_action`, which the mapper does
  not walk. Filed as F-74.
