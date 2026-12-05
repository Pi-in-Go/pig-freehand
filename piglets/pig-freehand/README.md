# pig-freehand

Fused [PiG](https://github.com/MichaelKinsy/PiG) Piglet implementing the **Freehand** agent harness ([arXiv:2612.02442](https://arxiv.org/abs/2612.02442), [microsoft/FreeHand](https://github.com/microsoft/FreeHand)).

> *Give the model a shell, its own memory, and a meter—and let it decide everything else.*

## Minimal or Enhanced

From the repository root:

```bash
pig --piglet ./piglet.yaml           # Minimal: Bash only
pig --piglet ./piglet-enhanced.yaml  # Enhanced: Bash, CodeMode, MCP, skills
```

Enhanced excludes native built-in tools such as `read`, `grep`, and `ls`, even through CodeMode. Bash loads skill files. Enhanced preserves PiG's configured MCP exposure modes, resource discovery, and project/skill instructions while keeping Freehand's editable memory and meter. Configure MCP and skills through PiG's normal settings. Both variants use native API tool declarations rather than a prose tool list.

## Build or install with PiG

To build a fused binary for your platform, run these commands from the repository root. If PiG reports that source is unavailable, set `PIG_SOURCE_ROOT` to the Git checkout for your installed PiG version.

```bash
devenv shell
pig piglet build ./piglet.yaml --format binary --out ./dist/pig-freehand \
    --targets "$(go env GOOS)/$(go env GOARCH)"
```

To build Enhanced instead, use `./piglet-enhanced.yaml` and an output such as `./dist/pig-freehand-enhanced` in the same build command. Both source manifests and their Go factories are included in this checkout.

To install the standalone component package into your PiG setup, run this command from the repository root.

```bash
pig install ./components/freehand
```

See the [repository README](../../README.md) for source invocation and verification, and the [component README](../../components/freehand/README.md) for configuration.
