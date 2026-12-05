# nina-ha-plugin

Nina's **Home Assistant plugin**: the home's competence. Its knowledge is the certified Metis domains for the
lights, the ventilation, the TV, the scenes and a room's comfort (`domains/`). Its binding is Home Assistant over
MCP. The architecture: nina-live `docs/design/plugins.md`.

- `plugin.yaml` is the manifest: the plugin's parts, and where each part not yet here lives now.
- `domains/<pkg>` holds the packages, moved here with their history from nina-narratives `devices/`, which now
  links them (`devices/<pkg> -> ../../nina-ha-plugin/domains/<pkg>`). Check this repo out beside nina-narratives.
- `domains/images.golden` holds each package's image, built in its composition with the pinned metisc.
- CI (`.github/workflows/certify.yml`) checks these images, then the catalog's whole certification with this
  version of the plugin in it. No LLM is involved.

Deployed by nina-ha-integration ("Nina with Home Assistant").

## Her hush (other players)

While the person and Nina talk, every sound stops (nina-live `music/hush.go`, fsttm-live's Husher). Her own radio
(`media_player.music_player_daemon`) is paused and resumed through the music tool (`nina_home_music` ops `pause`,
`resume`, `state`: playing, paused or idle and its media). Other players are opt-in: `hush_players` in her Settings
(a list of `media_player.*` ids; none by default). Through `nina_home_hush` (ops `hush`, `continue`) each listed player
that plays is paused (`media_pause`) and played on (`media_play`) when she sleeps, only if it is still paused on the
same media: one the person stopped, turned off or put something else on is left be. A TV often loses its place when
paused; list only the players that pause well.
