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
