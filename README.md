<p align="center">
  <img src="https://raw.githubusercontent.com/Pi-in-Go/pig-freehand/master/assets/card.webp" alt="pig-freehand — PiG Piglet" width="100%">
</p>

<h1 align="center">pig-freehand</h1>

<p align="center">
  Freehand agents for PiG, implemented in Go.
</p>

<p align="center">
  <a href="https://github.com/Pi-in-Go/pig-freehand/actions/workflows/ci.yml"><img src="https://github.com/Pi-in-Go/pig-freehand/actions/workflows/ci.yml/badge.svg?branch=master" alt="CI"></a>
  <img src="https://img.shields.io/badge/Go-1.26+-00ADD8" alt="Go: 1.26+">
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-blue" alt="License: MIT"></a>
  <br>
  <a href="https://github.com/microsoft/FreeHand"><img src="https://img.shields.io/badge/Upstream-microsoft/FreeHand-8A2BE2" alt="Upstream: microsoft/FreeHand"></a>
  <a href="https://pi-in-go.dev"><img src="https://img.shields.io/badge/PiG-pi--in--go.dev-25c99b" alt="PiG: pi-in-go.dev"></a>
</p>

---

`pig-freehand` implements [Microsoft Research's FreeHand](https://github.com/microsoft/FreeHand) v0.2.2 ([paper](https://arxiv.org/abs/2612.02442)) for [PiG](https://github.com/Pi-in-Go/PiG) 1.0.0, combining a minimal prompt, shell execution, editable conversation memory, and resource metering.

## Agents

| Agent | Capabilities |
| --- | --- |
| `freehand-minimal` | Bash execution with the minimal Freehand prompt. No CodeMode, MCP, or ambient extension and skill discovery. |
| `freehand-enhanced` | Bash, CodeMode, configured MCP servers, and workspace/user extensions and skills. PiG's native built-in tools stay disabled. |

Both agents provide an editable conversation transcript with validation and rollback, persistent edits in PiG session history, and context/token/cost metering. Neither agent is a security sandbox.

## Install

```sh
pig piglet pull 'github:Pi-in-Go/pig-freehand/freehand-minimal@0.1.1'
# or
pig piglet pull 'github:Pi-in-Go/pig-freehand/freehand-enhanced@0.1.1'
```

Prebuilt binaries for Linux, macOS, and Windows are on the [releases page](https://github.com/Pi-in-Go/pig-freehand/releases) (public signing key: [`release-keys/freehand.key.pub`](release-keys/freehand.key.pub)). Update with `pig piglet update freehand-minimal` or `freehand-enhanced`.

## Commands

| Command | Purpose |
| --- | --- |
| `/freehand status` | Show session and usage metrics |
| `/freehand transcript` | Print the editable transcript path |
| `/freehand reset-meter` | Reset resource counters |

Set options in `freehand.json` under PiG's configuration root (see [`components/freehand/README.md`](components/freehand/README.md#configuration)).

## Layout

```text
components/freehand/        Reusable Go extension
piglets/freehand-minimal/   Minimal agent manifest, frontend, PARITY.md, proof/
piglets/freehand-enhanced/  Enhanced agent manifest
docs/                       Development and release guides
```

## Upstream and license

Adapted from [microsoft/FreeHand](https://github.com/microsoft/FreeHand/tree/7e03582689beb0a696d5d593b6a59aee8b68107b) (Microsoft Research). Licensed under [MIT](LICENSE); see [`components/freehand/provenance.json`](components/freehand/provenance.json).

## Trademark

PiG is an independent project inspired by Pi. Pi is a trademark of Earendil Inc. PiG is not affiliated with, endorsed by, or sponsored by Earendil Inc.
