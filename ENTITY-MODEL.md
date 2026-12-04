# Home Assistant automation configuration

Nina has two MCP roles. Assist exposes the configured LLM API's tools. Its context snapshot resource, when offered, contains exposed state. The configuration role uses ha-mcp 9.2.0. Discover the tools actually enabled before planning a change. The tool names below belong to that configuration server. [Assist server](https://github.com/home-assistant/core/blob/dev/homeassistant/components/mcp_server/server.py) · [Configuration server at Nina's pin](https://github.com/homeassistant-ai/ha-mcp/blob/v9.2.0/src/ha_mcp/tools/tools_config_automations.py)

| Operation | Tool and arguments | Effect |
|---|---|---|
| Discover and inspect | ha_search by automation domain, then ha_config_get_automation(entity_id or config ID) | Reads stored configuration, hash, load validation and available references |
| Create | ha_config_set_automation(config) with no entity_id | Creates a stored automation |
| Update | Read current config, edit the complete body and call ha_config_set_automation(entity_id, config, config_hash) | Replaces configuration. On a conflict, read again before proposing a replacement |
| Enable / disable | ha_call_service with domain automation, service turn_on or turn_off and target entity_id | Arms or disarms triggers. turn_off can also stop active actions via stop_actions |
| Delete | ha_config_remove_automation(entity_id or config ID) | Permanently removes the configuration, including disabled automations |
| Inspect execution | ha_get_automation_traces | Reads recorded runs |

An unused config ID on set can create an automation. Resolve the intended existing ID before editing. A successful write and a successfully loaded automation are separate observations. Read back the configuration and its validation. Registry disablement is separate from the on/off state. [Automation services](https://www.home-assistant.io/docs/automation/services/)
