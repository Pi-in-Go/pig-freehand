# freehand-minimal

Fused [PiG](https://github.com/MichaelKinsy/PiG) Piglet for the **Freehand** agent harness ([arXiv:2612.02442](https://arxiv.org/abs/2612.02442), [microsoft/FreeHand](https://github.com/microsoft/FreeHand)).

> *Give the model a shell, its own memory, and a meter—and let it decide everything else.*

This Piglet selects the installable [`@pi-in-go/pig-freehand`](../../components/freehand) package. It exposes Bash only, keeps Freehand's exact short prompt, and strips CodeMode, tool search, and MCP. It does not discover workspace or user extensions or skills.

The authored `piglet.yaml` points at `../../components/freehand`. PiG rejects that path because it escapes the Piglet directory. Stage a copy before validating, running, or building.

## Run

From the repository root:

```bash
sh scripts/stage-piglets.sh
pig --piglet ./dist/staged/piglets/freehand-minimal/piglet.yaml
```

## Build or install

To build a fused binary for your platform, run these commands from the repository root. If PiG reports that source is unavailable, set `PIG_SOURCE_ROOT` to the Git checkout for your installed PiG version.

```bash
sh scripts/stage-piglets.sh
devenv shell
pig piglet build ./dist/staged/piglets/freehand-minimal/piglet.yaml --format binary --out ./dist/freehand-minimal \
    --targets "$(go env GOOS)/$(go env GOARCH)"
```

To install the extension package without this Piglet:

```bash
pig install ./components/freehand
```

That install loads the Minimal entrypoint only. The resource ceiling above applies when you run this Piglet. For the CodeMode, MCP, and skills variant, use [`freehand-enhanced`](../freehand-enhanced/README.md).

See the [repository README](../../README.md) for verification and the [component README](../../components/freehand/README.md) for configuration.
