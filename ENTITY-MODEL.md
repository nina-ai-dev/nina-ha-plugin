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

## Objects and connections

| Object | Identity | Attributes and connections |
|---|---|---|
| Automation definition | HA instance + config ID | Alias, description, mode, variables, ordered actions, triggers and conditions. Its entity_id can change. A blueprint instance references a blueprint path and fills named inputs |
| Automation entity | Instance + entity_id | Current on/off state, last_triggered and active run count. Registry relates it to stored definition |
| Trigger | Position in definition version, optional user trigger ID | Fires on a state change, event, time or another supported trigger. Several triggers may share an ID. A trigger starts evaluation |
| Condition | Position in condition tree | Tests a state, time, trigger ID or template. Top-level conditions must pass before actions start. Nested groups combine conditions |
| Action | Position in versioned sequence | Calls a service with target/data or performs a control step such as choose, delay or nested sequence |
| Entity, device, area | Instance + entity_id, device registry ID, area registry ID | Entity represents a capability of a device; a device or entity may be assigned to an area. An area target resolves to the applicable entities when a service runs |
| Service | Domain + service name | Defines accepted target and data fields. An action can call scene.turn_on for a stored scene or call a script with variables |
| Scene, script | Scene or script entity_id | A scene describes desired entity states. A script contains reusable actions. Invoking either can change the world |
| Run | Automation + trace run ID | One trigger firing, evaluated conditions, executed steps and outcome. Mode single/restart/queued/parallel controls overlap |

For a motion light, a state trigger references the motion sensor, a condition tests darkness, and an action calls light.turn_on with an area target. Saving the definition changes future behavior. A later trace and observed light state provide distinct evidence about a particular run. [Automation structure](https://www.home-assistant.io/docs/automation/yaml/) · [Action sequences](https://www.home-assistant.io/docs/scripts/)

The configuration bridge maps creation, replacement, enablement, disablement and deletion to install, revise, arm, disarm and retire on Nina's automation_definition subclass of plan. An enable or disable call addresses the definition through its runtime entity. The five deeds describe configuration changes and await agency classification before execution. The scenes member's set/scene deed selects the home's active mode.


## Checking the model

Set METISC to the compiler and NINA_NARRATIVES to the narratives checkout. Run python -m pytest -q test_service_ontology.py. The check grounds Nina's class hierarchy and deed applicability, validates entity references, and accounts for every mutating tool variant in the configuration bridge.
