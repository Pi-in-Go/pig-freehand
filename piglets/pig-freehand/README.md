# pig-freehand

Fused [PiG](https://github.com/MichaelKinsy/PiG) Piglet implementing the **Freehand** agent harness ([arXiv:2612.02442](https://arxiv.org/abs/2612.02442), [microsoft/FreeHand](https://github.com/microsoft/FreeHand)).

> *Give the model a shell, its own memory, and a meter—and let it decide everything else.*

## Build & Run with PiG

```bash
# Build a standalone fused Piglet binary
pig piglet build ./piglets/pig-freehand

# Or install the standalone component Package into an existing PiG setup
pig install ./components/freehand
```

See the [repository README](../../README.md) and [component README](../../components/freehand/README.md) for architecture, configuration, and test instructions.
