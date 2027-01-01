<p align="center">
  <img src="https://raw.githubusercontent.com/Pi-in-Go/pig-freehand/master/assets/card.webp" alt="pig-freehand — PiG Piglet" width="100%">
</p>

# freehand-minimal

A minimal Freehand agent for PiG 1.0.0: Bash execution, editable conversation memory, and resource metering. Tracks upstream `microsoft/FreeHand` v0.2.2 (`7e035826`).

This agent uses the short Freehand prompt and disables CodeMode, MCP, and ambient extension and skill discovery. PiG's native built-in tools are not exposed.

## Install

```sh
pig piglet pull 'github:Pi-in-Go/pig-freehand/freehand-minimal@0.1.1'
```

Run the binary at the path printed by PiG. See the [project README](../../README.md#install) for platforms and updates, or the [development guide](../../docs/development.md) for source execution.

For CodeMode, MCP, and skills, see [freehand-enhanced](../freehand-enhanced/README.md).
