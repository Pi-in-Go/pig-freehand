# Releases

Each agent has an independent release namespace:

- `freehand-minimal/v<VERSION>`
- `freehand-enhanced/v<VERSION>`

The version must match `release.version` in the agent's `piglet.yaml`.

## Release workflow

The tag-triggered workflow builds PiG from a pinned commit, stages the agent resources, and builds signed binaries on native runners. It collects the binaries and publishes a GitHub Release with a signed index and checksums.

The workflow requires the `PIGLET_SIGNING_KEY` repository secret. The corresponding public key is stored in `release-keys/freehand.key.pub`. Never commit the private key.

Review and test the release commit before creating a tag. Supply a tag message explicitly to avoid opening an interactive editor:

```sh
git tag -s AGENT/vVERSION -m 'AGENT VERSION' COMMIT_SHA
git push origin refs/tags/AGENT/vVERSION
```

Replace `AGENT`, `VERSION`, and `COMMIT_SHA` with the reviewed agent name, release version, and commit. Check every workflow job and verify the published binaries before documenting the release as available.

## Installation after publication

For a published version:

```sh
pig piglet pull 'github:Pi-in-Go/pig-freehand/AGENT@VERSION'
```

PiG verifies the release and prints the installed binary path. Execute that binary to start the agent. Pulling a binary does not register its source declaration for `pig --piglet`.
