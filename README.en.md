<p align="center">
  <img src="docs/logo-ghost-wave-effect.svg" alt="Reasonix Studio" width="360"/>
</p>

<h3 align="center">Reasonix Studio</h3>
<p align="center">A local coding agent you can leave running · Lx maintained branch</p>

<p align="center">
  <a href="./README.md">简体中文</a>
  &nbsp;·&nbsp;
  <strong>English</strong>
</p>

<p align="center">
  <a href="./LICENSE"><img src="https://img.shields.io/badge/license-MIT-8b949e.svg?style=flat-square&labelColor=161b22" alt="license"/></a>
  <img src="https://img.shields.io/badge/based%20on-studio--v2.4.0-58a6ff.svg?style=flat-square&labelColor=161b22" alt="based on studio-v2.4.0"/>
</p>

<br/>

> [!NOTE]
> The upstream [esengine/DeepSeek-Reasonix](https://github.com/esengine/DeepSeek-Reasonix) has been archived. This is not a successor — it is one person's copy, kept in the shape that suited them.

## About this branch

This project is built on [esengine/DeepSeek-Reasonix](https://github.com/esengine/DeepSeek-Reasonix) at `studio-v2.4.0`.

I have been using it myself the whole time and stopped following upstream features long ago. Half a year with Reasonix: from the earliest releases through Reasonix Studio, and then I simply stayed on Studio. Seeing upstream archived was a strange feeling, so I tidied up the version I had been running and put it out.

## What this version changes

On top of `studio-v2.4.0`:

| Area | What it does |
| --- | --- |
| **Images** | Send images; the model can also call `view_image` to inspect local files, and shows images inline when the model supports it |
| **Built-in browser** | Ported from the latest upstream baseline; uses the fixed Chromium bundled with the app so the model can open, read, operate and debug pages |
| **Conversation export** | Export a whole conversation to Markdown, to a location you pick |
| **Built-in prompt** | Ships an optimized built-in prompt, switchable back to the original at any time |
| **Compaction** | Both the compaction threshold and the compaction reasoning effort are configurable, so a long context stops running up the bill |
| **Built-in timers** | The model can create, inspect and stop reminders inside a conversation |

### Things worth knowing

- **Compaction threshold** is the share of the context window that triggers compaction — range `0.10–0.90`, default `0.28`. Lower means earlier compaction and lower cost, but less history kept.
- **Compaction reasoning effort** applies to compaction only. Replies keep whatever effort you normally set.
- **Built-in prompt** and **send timestamps**: switching either mid-session **invalidates that session's prefix cache** — start a new conversation if you want to change them.
- **Built-in browser** off means browser tools are not sent to the model. It uses the Chromium bundled with the app and never touches your system browser.
- **Allow invalid HTTPS certificates** only applies to newly created isolated browser contexts; certificates are still verified by default.
- **Built-in timers** off only pauses creation and delivery — existing timers are kept.

All of these live under **Settings → Custom**. Nothing here is a redesign; it is simply what I need day to day. If it does not fit how you work, switching to something else is entirely fine — this is published for the people who want it.

## Why not build on the final upstream release

Because the worst part of using Reasonix was the release cadence: frequent updates that did not always weigh stability, shipping a pile of new problems each time (some features felt like they went out before anyone had used them for two days). Features that worked fine in one release were deleted or reworked in the next, while the things newly added were often things I never needed.

So around `2.4.0` I pulled the code and started maintaining it myself, and I have been improving it ever since. To stay stable, **this version will not be re-ported onto the latest upstream code**; I only port features I actually find useful.

The trade-off is direct: SSH — genuinely useful — is still unsupported. If I need it, I will implement remote access in a different way.

## Install

Desktop only (Reasonix Studio), with two ways to get it.

### Option 1: Download a build

Grab the package for your platform from [Releases](https://github.com/naxleldzmqu04443/ReasonixStudio-Lx/releases):

| Platform | Package | Architecture |
| --- | --- | --- |
| Windows | `.exe` installer | x64 |
| Linux | `.deb` / `.AppImage` | x64 |
| macOS | `.dmg` / `.zip` | Apple Silicon / Intel |

> Builds are **unsigned**. On Windows the first run triggers SmartScreen — choose "More info → Run anyway"; on macOS right-click → Open, or allow it under System Settings → Privacy & Security.

### Option 2: Build from source

Requires **Go 1.25+**, **Node 20+** and **pnpm 10**.

```sh
git clone https://github.com/naxleldzmqu04443/ReasonixStudio-Lx.git
cd ReasonixStudio-Lx

# frontend
pnpm --dir desktop/frontend-next install
pnpm --dir desktop/frontend-next build

# Go backend (swap win-x64 for your target: win-x64 / linux-x64 / mac-arm64 / mac-x64)
mkdir -p desktop/electron/bin/win-x64
(cd desktop && CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -tags desktop -ldflags "-s -w" \
  -o electron/bin/win-x64/reasonix-electron-host.exe ./electron-host)

# package
pnpm --dir desktop/electron install
pnpm --dir desktop/electron dist:win     # or dist:linux / dist:mac
```

Artifacts land in `desktop/electron/dist/`.

## Quick start

1. Install and launch Reasonix Studio
2. Configure a provider and a model in the app
3. Start a conversation

Most switches live under **Settings → Custom**: image input, letting the model show images, built-in browser, built-in timers, completion notifications, compaction threshold, reasoning effort and so on.

## Documentation

Most upstream docs still apply:

- [Guide](./docs/GUIDE.md)
- [CLI reference](./docs/CLI.md)
- [Configuration paths](./docs/CONFIG_PATHS.md)
- [Checkpoints and rewind](./docs/CHECKPOINTS.md)
- [Extensions](./docs/EXTENSIONS.md)

## Acknowledgments

- Upstream project [esengine/DeepSeek-Reasonix](https://github.com/esengine/DeepSeek-Reasonix) and all of its contributors

## License

MIT — see [LICENSE](./LICENSE)