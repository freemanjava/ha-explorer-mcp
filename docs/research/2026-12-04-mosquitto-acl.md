# Mosquitto App: how a custom ACL is applied (F-66, `P10-21`)

**Status: both parts done 2026-12-04.** Every claim is marked **source** (read in code, not run) or
**observed** (seen on the Pi, App 7.1.3).

## Pinned versions

The Pi runs **7.1.3** (observed, App Info page), the same as upstream
`home-assistant/app-mosquitto` `mosquitto/config.yaml` = App **7.1.3**, which builds Mosquitto **2.1.4** and
`mosquitto-go-auth` **3.0.0** (Dockerfile). 

## Part one — from source

1. **How the custom config is included.** (source: `mosquitto.gtpl`) With `customize.active: true` the template
   emits `include_dir /share/<customize.folder>`. Mosquitto reads every `*.conf` there. The folder is
   `/share/mosquitto` by default (`config.yaml`), so `acl.conf` holding `acl_file /share/mosquitto/accesscontrollist`
   is the documented way (App `DOCS.md`, "Access Control Lists"). The include sits after the `auth_plugin` lines and
   before the listeners.
2. **The App's own ACL is not an `acl_file`.** (source: `mosquitto.gtpl`, `mosquitto.sh`) Authentication and
   authorisation go through `go-auth.so` with backends `files,http`. `/etc/mosquitto/acl` (`files` backend) holds only
   bare `user <name>` lines for `homeassistant`, `addons` and each `logins` entry — no `topic` lines. `/etc/mosquitto/pw`
   holds the hashes. Passwords of Home Assistant users are checked by the `http` backend (`/authentication` → Supervisor
   `/auth`).
3. **The `http` backend grants every ACL and superuser check.** (source: `nginx.gtpl`) `location = /superuser` and
   `location = /acl` both `return 200`. go-auth's `http` backend turns a 200 into "true". No backend option restricts
   which checks it answers (`auth_opt_http_*_register` is not set), so it is registered for user, ACL and superuser
   checks (`setCheckers`, go-auth 3.0.0).
4. **Consequence for any user the plugin authenticates.** (source: go-auth `backends.go` `checkSuperuserThenACL`) The
   superuser check runs first over all registered backends; `http` answers true for every username, so
   `AuthAclCheck` returns `AuthGranted` for every topic and access. This holds for `logins` users and Home Assistant
   users alike. The App's reserved `homeassistant` and `addons` are therefore not special in the ACL path.
5. **The native `acl_file` is consulted only if the plugin defers.** (source: Mosquitto 2.1.4 `plugin_acl_check.c`,
   `plugin_init.c`) Legacy `auth_plugin` libraries are registered first (`mosquitto_security_init` loops the plugins,
   then calls `mosquitto_security_init_default`, which registers `acl_file__check`). `plugin__acl_check` returns at the
   first callback answering anything other than `PLUGIN_DEFER`/`PLUGIN_IGNORE`. A v4 plugin answering granted or denied
   never defers, and go-auth answers `AuthGranted`/`AuthRejected`/`AuthError`, not defer.
6. **Conclusion from source (confirmed by Part two).** A custom `acl_file` listing only the inspector login most likely
   **restricts nothing**: the plugin grants first and the native file is never reached. The same source says it would
   also deny nothing for `homeassistant` and `addons` — so the App's worry (F-66: "an `acl_file` may deny every client
   not listed") is probably moot in the other direction too. The DOCS note "if you choose to enable ACLs, grant these
   users readwrite" describes plain Mosquitto semantics and may not apply here.
7. **`allow_anonymous`.** (source: `DOCS.md`) Not supported; every connection needs a username and password.
8. **Special characters.** (source: `mosquitto.gtpl`) `auth_plugin_deny_special_chars false`, so `/`, `+`, `#` in
   usernames and client ids are not pre-denied.

## Part two — on the Pi (owner, 2026-12-04)

**Rollback, written before the change:** copy the Mosquitto App's YAML aside (it holds passwords; outside the repo);
set `customize.active: false` and `debug` off; delete `/share/mosquitto/acl.conf` and
`/share/mosquitto/accesscontrollist`; restart the App; confirm Home Assistant's MQTT integration and Zigbee2MQTT
reconnect. `/share/mosquitto/` did not exist before.

**ACL text applied** (`/share/mosquitto/acl.conf` holds `acl_file /share/mosquitto/accesscontrollist`):

```text
user addons
topic readwrite #

user homeassistant
topic readwrite #

user ha_inspector
topic read zigbee2mqtt/#
```

Applied with `customize: {active: true, folder: mosquitto}` and `debug: true` (temporary), App restarted.

**Observed:**

1. Before the ACL, `ha_inspector` read `zigbee2mqtt/#`, and published `canary/before` which a subscriber received (baseline).
2. After the ACL: the broker started, with no `acl_file` error in the log, and Home Assistant and Zigbee2MQTT kept publishing
   and receiving (broker log shows both clients' traffic after the restart).
3. The debug log shows, for `homeassistant` and for `ha_inspector`: `superuser check with backend Files`, then
   `… backend HTTP`, `http request approved for <user>`, `superuser <user> acl authenticated with backend HTTP`,
   `Acl is true for user <user>` and a granted ACL cache entry. Claims 3 and 4 hold.
4. **Decisive:** with the ACL applied, `ha_inspector` published `canary/after`, and a subscription held by the same
   login (`canary/#`, outside `zigbee2mqtt/#`) received it. The `acl_file` restricted neither the subscription nor
   the publish. Claims 5 and 6 hold: **the custom ACL has no effect on any login.**
5. Not observed: `get_mqtt_messages` after the change (owner did not run it); a second login as the receiving client
   (the receiver used the same login, which still proves the publish was not dropped).

**Consequence.** On App 7.1.3 `INSTALL.md` §5's "an ACL that lets it read the Zigbee2MQTT base topic and nothing else" does not
hold: the broker gives every login read and write on every topic. Read-only rests on the inspector's binary (no PUBLISH
encoder, D-10-4) alone. The documented route cannot add a second layer. Whether any other route can (per-listener
settings, a separate listener with its own `acl_file`, a different broker) is untested and is a new question.

No credential, device name or address is in this note.
