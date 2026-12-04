# Zigbee2MQTT friendly names and the topics under its base

Dated observation for `P10-16` (F-69). Feeds `P10-17` (D-10-12). Stale by design.

## What was asked

Four questions, from `docs/development/phases/10-extended-read.md` `P10-16`: what
Zigbee2MQTT refuses in a friendly name; where a name with `/` is published; which
topics under the base Zigbee2MQTT publishes itself and whether a device name can
collide with them; whether a retained topic under the base carries a credential.

## How it was observed

**Read in source only. Nothing was seen on the Pi** and no device name appears here.

- Version: the Pi's `list_apps` reported the App `Zigbee2MQTT` at `2.14.4-1`
  (observed 2026-12-04). The source below is the upstream tag `2.14.4`, commit
  `11eb3b11ecf942e1668ffefa250dc039734e30c6` of `Koenkk/zigbee2mqtt`, fetched with
  `gh api repos/Koenkk/zigbee2mqtt/contents/<file>?ref=2.14.4`. That the App's `2.14.4-1`
  packages upstream `2.14.4` is **inferred from the version string**, not observed.
- Line numbers are in that commit. Paths are relative to the repository root.

## Answers

### 1. What does name validation refuse?

`lib/util/utils.ts:225-241`, `validateFriendlyName`. It refuses exactly:

- an empty name;
- a name that starts or ends with `/`;
- a control character: U+0000–U+001F, U+007F–U+009F, U+FDD0–U+FDEF, and any code
  unit whose low 16 bits are 0xFFFE or 0xFFFF (`utils.ts:193-201`) — so NUL is refused;
- a name matching `/.*\/\d*$/`, that is a trailing `/` followed by zero or more digits
  (the `/` + empty case is already covered by the second rule);
- `#` or `+` anywhere.

It is called from `lib/util/settings.ts:295` (settings validation), `:602` (`addGroup`)
and `:681` (`changeFriendlyName`). `addGroup` and `changeFriendlyName` also refuse a name
already used by a device or a group (`settings.ts:605`, `:683`).

**It has no reserved words.** It does not refuse `bridge`, `bridge/…`, a name ending in
`/set`, `/get` or `/availability`, `//` inside a name, or a name with a leading or
trailing space. An inner `//` gives an empty topic level.

*Unanswered:* the device-rename path for a *device* (as opposed to a group) is
`changeFriendlyName`; where a device's name is first set at pairing was not read.
The validation in settings load (`settings.ts:295`) covers a name written in
`configuration.yaml` either way.

### 2. Where is a name with `/` published?

Yes, each `/` makes a topic level.

- State: `lib/controller.ts:451`, `this.mqtt.publish(entity.name, …)`.
- Availability: `lib/extension/availability.ts:279-281`, topic
  `` `${entity.name}/availability` ``, retained, qos 1.
- `lib/mqtt.ts:212-221` prefixes `<base_topic>/` and does no escaping. It skips a publish
  whose topic contains `+` or `#` (logged), a second guard behind the validation.

### 3. Which topics under the base does Zigbee2MQTT publish itself?

Static `bridge/*` topics published or answered in `lib/extension/bridge.ts` and
`lib/mqtt.ts`: `bridge/state` (`mqtt.ts:62,158,190`), `bridge/info`,
`bridge/devices`, `bridge/groups`, `bridge/definitions`, `bridge/event`,
`bridge/logging`, and `bridge/response/*` / `bridge/request/*` (the full list found in
`bridge.ts`: `response/action`, `backup`, `coordinator_check`,
`device/{generate_external_definition,interview,options,remove,rename,reporting/configure,reporting/read}`,
`group/{add,options,remove,rename}`, `health_check`, `install_code/add`, `options`,
`permit_join`, `restart`, `touchlink/{factory_reset,identify,scan}`; `request/device/remove`,
`request/group/remove`). The list is of string literals found by pattern; a topic built
dynamically was not enumerated.

Per entity: `<name>`, `<name>/availability`. Commands it **subscribes to**, not
publishes: `<name>/set`, `<name>/get`, with optional endpoint and attribute levels
(`lib/extension/publish.ts:36-57`).

**Collision.** Validation does not refuse any of them (question 1). The only guard is
in the command parser: `publish.ts:16` and `:46` build
`^<base>/(?!bridge/)(.+?)/(get|set)(?:/(.+))?$`, whose comment says *"device names may
legitimately start with 'bridge'"*. So:

- a device named `bridge` (no slash) is accepted; its state topic is `<base>/bridge`,
  which no `bridge/*` topic equals;
- a device named `bridge/state` or `bridge/info` is accepted by validation and would publish
  its state on the retained bridge topic (not tested; follows from `controller.ts:451`);
- a device named `x/set` or `x/availability` would publish on, or beside, the command and
  availability topics of a device named `x`.

*Unanswered:* what Zigbee2MQTT does at startup with two entities whose published topics
coincide. Not read.

### 4. Does a retained topic under the base carry a credential?

`lib/extension/bridge.ts:807-812`, `publishInfo`: it copies the settings and deletes
`advanced.network_key`, `mqtt.password` and `frontend.auth_token` before publishing
`bridge/info`. So in `2.14.4` those three are **not** in `bridge/info`.

*Unanswered:* the rest of the copied settings object (`mqtt.user`, `mqtt.server`,
serial port, `pan_id`, `ext_pan_id`, `frontend` host and port, and any other option a
user adds) is published and was not audited field by field. `bridge/devices` and
`bridge/groups` carry device identifiers (`ieee_address`) and friendly names; their
content was not re-read here. The Pi's broker content is not in this note.

## What it means for the plan

- A name with `/` is legal and published as extra levels (answer 2): F-69's premise holds.
- Validation leaves collisions open (answer 3): D-10-12 option (a) must itself reject a
  name whose topics could land on `bridge/…`, `<x>/set`, `<x>/get` or `<x>/availability`;
  the exact-match against `bridge/devices` does not by itself prove a name is safe.
- The three credentials Zigbee2MQTT knows about are stripped upstream (answer 4); that is
  not a reason to stop the scrubber, since the rest of `bridge/info` was not audited.
