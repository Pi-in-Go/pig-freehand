# pig-freehand

Go extension and fused [PiG](https://github.com/MichaelKinsy/PiG) Piglets for the Freehand agent harness.

Freehand is Microsoft Research's short-prompt harness ([paper](https://arxiv.org/abs/2612.02442), [FreeHand](https://github.com/microsoft/FreeHand)).

## Install

```bash
pig piglet pull 'github:Pi-in-Go/pig-freehand/freehand-minimal@0.1.0'
pig piglet pull 'github:Pi-in-Go/pig-freehand/freehand-enhanced@0.1.0'
```

Pull prints the binary path. Run that file.

| Piglet | Includes |
|---|---|
| **freehand-minimal** | Bash only. The Freehand prompt. No CodeMode, MCP, or skill discovery. |
| **freehand-enhanced** | Bash, CodeMode, configured MCP servers, and skills. No native built-in tools. |

Both keep an editable transcript, rollback, and a resource meter. Tools are declared to the model API. Enhanced keeps PiG project, skill, and MCP instructions, and does not enable PiG's built-in file tools.

Configure MCP servers and skills in PiG. Freehand options go in `freehand.json` under PiG's configuration root. `/freehand status`, `/freehand transcript`, and `/freehand reset-meter` report the session.

To add the extension to an existing PiG session, without either Piglet:

```bash
pig install 'git:https://github.com/Pi-in-Go/pig-freehand.git@freehand-minimal/v0.1.0#subdirectory=components%2Ffreehand'
```

That installs the Minimal entrypoint only.

## Development

Stage, then validate or build:

```bash
sh scripts/stage-piglets.sh
pig piglet validate dist/staged/piglets/freehand-minimal/piglet.yaml
pig piglet validate dist/staged/piglets/freehand-enhanced/piglet.yaml
```

`devenv test` runs the package, Piglet, and end-to-end checks.

A release is the tag `freehand-<variant>/v<version>`, for example `freehand-minimal/v0.1.0`. The tag version must match `release.version` in that Piglet. CI builds the signed binaries and publishes the GitHub Release. The signing key is the `PIGLET_SIGNING_KEY` repository secret. The public key is [`release-keys/freehand.key.pub`](release-keys/freehand.key.pub).

## Credits

Zezi Zeng, Yuke Zhao, Muzhao Tian, Yifan Yang, Qi Dai, Bei Liu, Kai Qiu, Bohan Zhuang, Jihua Zhu, and Chong Luo, Microsoft Research. FreeHand revision `a60d2bf`, MIT License. PiG is [github.com/MichaelKinsy/PiG](https://github.com/MichaelKinsy/PiG), MIT License.
