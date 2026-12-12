# nina-ha-plugin

Nina's **Home Assistant plugin**: the home's competence. Its knowledge is the certified Metis domains for the
ventilation, the TV, the scenes and a room's comfort (`domains/`), built on Home Assistant's entity schema. Its
binding is Home Assistant over MCP: the home's discovery (`discover/`) and the carrier of the world's orders. The
lights are no longer here: since nina-narratives HOME-MODEL.md §10 step 7 her member `devices` (nina-narratives
`devices/devices`, provider-neutral) takes every provider's devices by subject. The architecture: nina-live
`docs/design/plugins.md`.

- `plugin.yaml` is the manifest: the plugin's parts, and where each part not yet here lives now.
- `domains/<pkg>` holds the packages, moved here with their history from nina-narratives `devices/`, which now
  links them (`devices/<pkg> -> ../../nina-ha-plugin/domains/<pkg>`). Check this repo out beside nina-narratives.
- `domains/images.golden` holds each package's image, built in its composition with the pinned metisc.
- CI (`.github/workflows/certify.yml`) checks these images, then the catalog's whole certification with this
  version of the plugin in it. No LLM is involved.

Deployed by nina-ha-integration ("Nina with Home Assistant").

## The module

From 0.5.0 the plugin is a WASM module in Nina's own process (nina-live `wasmplug/ABI.md`; plugin-unification): `nina-ha.wasm`,
built from `cmd/nina-ha-module` (the edge: her facilities and its exports) over package `hamod` (the plugin: her home's
`nina_home_*` calls as `cmd/nina-ha` answered them, the following of Home Assistant's changes, the device commands, the
observed lines, the radar, the glow, her tasks' `ha_*` tools over her MCP client). It links no `fmt`, `reflect`, `os`,
`net`, JSON or YAML package (`internal/jx` is its JSON); Home Assistant is reached only through her facilities: `http`,
`http_start` (tick work), a websocket by `sock_open` (pushed: the changes; pulled, `Pull: yes` and `sock_recv`: the
registries and albums within one call), `mcp`, `taste`, `tell`, `clock`. It needs a Nina with `sock_recv` and `taste`.

    GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -o nina-ha.wasm ./cmd/nina-ha-module        # plain Go, to try
    tinygo build -target=wasip1 -buildmode=c-shared -no-debug -opt=z -o nina-ha.wasm ./cmd/nina-ha-module   # as released

Its tests (`CGO_ENABLED=0 go test ./hamod`) run it over a fake host and a fake Home Assistant (REST and websocket on
the loopback); the glow's are against the process's own host (`glow.Host`). The process (`cmd/nina-ha`, `ha`, `hass`,
`hatools`) stays as source, and its tests, until Nina's process path retires.

## Its own self-check

The module tells Nina the state of its link to Home Assistant (`tell("plugin_health")`, nina-live `wasmplug/ABI.md`
and `docs/design/plugin-health.md`; `hamod/health.go`), when it changes and once after its start. Its evidence: its
readings' websocket (`auth_ok`, `auth_invalid`, a lost connection), each REST call, and a plain question of its own
(`GET /api/`) at its start, every five minutes, and every minute while not well.

| link | when | what the person can do |
|---|---|---|
| `well` | Home Assistant answered and took the token (a 500 from a failing service is an answer too) | |
| `refused` | Home Assistant refuses the token: the websocket's `auth_invalid`, or 401/403 to the plain question. A 401 to one call alone is checked by the plain question first | a new long-lived access token, given on her Settings, Home Assistant |
| `unreachable` | no answer (the network, or 502/503/504) for half a minute: the first failure is not said, the question is asked again thirty seconds on | check that Home Assistant runs and is on the network |
| `unset` | its token is not set: not set up. Nothing failed: the person is told nothing, its devices are away, its card says "not set up yet" | give its address and a token on her Settings, Home Assistant |

When Home Assistant takes the token again, the readings' socket a refused token stopped is opened again. A Nina from
before the value `unset` (she refuses it) is told nothing of a plugin not set up, asked once, and never `unsigned`
in its place. Tests: `hamod/health_test.go`, over the fake Home Assistant (no real token).

## Her hush (other players)

While the person and Nina talk, every sound stops (nina-live `music/hush.go`, fsttm-live's Husher). Her own radio
(`media_player.music_player_daemon`) is paused and resumed through the music tool (`nina_home_music` ops `pause`,
`resume`, `state`: playing, paused or idle and its media). Other players are opt-in: `hush_players` in her Settings
(a list of `media_player.*` ids; none by default). Through `nina_home_hush` (ops `hush`, `continue`) each listed player
that plays is paused (`media_pause`) and played on (`media_play`) when she sleeps, only if it is still paused on the
same media: one the person stopped, turned off or put something else on is left be. A TV often loses its place when
paused; list only the players that pause well.
