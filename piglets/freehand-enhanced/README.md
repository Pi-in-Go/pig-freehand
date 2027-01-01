<p align="center">
  <img src="https://raw.githubusercontent.com/Pi-in-Go/pig-freehand/master/assets/card.webp" alt="pig-freehand — PiG Piglet" width="100%">
</p>

# freehand-enhanced

A Freehand agent for PiG 1.0.0 with CodeMode, configured MCP servers, and workspace and user extensions and skills. Tracks upstream `microsoft/FreeHand` v0.2.2 (`7e035826`).

The agent preserves PiG's project, skill, and extension instructions alongside Freehand's editable conversation memory and resource meter. PiG's native built-in tools remain disabled, including through CodeMode.

Configure MCP servers and skills in PiG. Bash and enabled integrations retain their normal host access; this agent is not a security sandbox.

## Install

```sh
pig piglet pull 'github:Pi-in-Go/pig-freehand/freehand-enhanced@0.1.1'
```

Run the binary at the path printed by PiG. See the [project README](../../README.md#install) for platforms and updates, or the [development guide](../../docs/development.md) for source execution.

For the minimal prompt and no ambient resources, see [freehand-minimal](../freehand-minimal/README.md).
