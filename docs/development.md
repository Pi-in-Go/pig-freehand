# Development

## Requirements

- PiG with Piglet support.
- A Go toolchain compatible with the selected PiG source.
- A POSIX shell and standard command-line utilities for staging.
- A configured model provider for interactive sessions.

The repository includes a devenv environment for development and testing. The extension targets PiG 1.0.0 and declares PiG SDK v0.9.6; PiG stages its SDK for the verification suite.

## Run from source

From the repository root:

```sh
sh scripts/stage-piglets.sh
pig --piglet dist/staged/piglets/freehand-minimal/piglet.yaml
```

For Enhanced:

```sh
pig --piglet dist/staged/piglets/freehand-enhanced/piglet.yaml
```

Staging copies the shared package into each agent's resource directory. PiG requires local resource paths to remain within the Piglet directory. Edit source files under `components/` and `piglets/`, not generated files under `dist/`. Run staging again after changes.

## Test

```sh
devenv test
```

The verification script validates the package and staged Piglets, runs unit and SDK wire tests, compiles the Enhanced entrypoint, and runs end-to-end tests. The Go tests use the race detector. End-to-end tests use local mock model and MCP servers, without provider credentials.

## Use the extension separately

```sh
pig install ./components/freehand
```

This installs the default Freehand entrypoint without an agent's tool restrictions. Do not load both Freehand entrypoints in one session: both register the extension name `freehand`.
