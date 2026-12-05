# freehand-enhanced

Fused [PiG](https://github.com/MichaelKinsy/PiG) Piglet for **Freehand Enhanced**: the same editable memory and resource meter, with CodeMode, configured MCP servers, and skills.

This Piglet selects the thin `extensions/freehand-enhanced` entrypoint, not a second extension. Both factories register as `freehand`, and Piglet YAML cannot pass the prompt-composition flag. The entrypoint keeps PiG's project, skill, and extension instructions. CodeMode, tool search, and the MCP adapter stay active. Workspace and user extensions and skills are discovered. Native built-in tools such as `read`, `grep`, and `ls` stay excluded, including through CodeMode. Bash loads skill files.

Configure MCP and skills through PiG's normal settings, not in `freehand.json`.

The authored manifest points outside its directory. PiG rejects that until `scripts/stage-piglets.sh` copies the package beside the Piglet and rewrites the origins.

## Run

From the repository root:

```bash
sh scripts/stage-piglets.sh
pig --piglet ./dist/staged/piglets/freehand-enhanced/piglet.yaml
```

## Build

```bash
sh scripts/stage-piglets.sh
devenv shell
pig piglet build ./dist/staged/piglets/freehand-enhanced/piglet.yaml --format binary --out ./dist/freehand-enhanced \
    --targets "$(go env GOOS)/$(go env GOARCH)"
```

Do not `pig install` the enhanced entrypoint beside `extensions/freehand`. Installing [`components/freehand`](../../components/freehand) publishes the Minimal factory only. For the exact short prompt and no ambient resources, use [`freehand-minimal`](../freehand-minimal/README.md).
