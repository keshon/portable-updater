![Portable Updater](docs/images/readme-banner.png)

# Portable Updater

Update a portable app from GitHub Releases without picking the same archives and unpacking them by hand every time. Put one copy of Portable Updater beside each app, choose the build once, then run the updater whenever you want a new version.

One copy can update llama.cpp and its CUDA libraries together. Another can update PCSX2 and keep your emulator settings. Each copy remembers its own choices in `updater.json`.

![llama.cpp setup with the Windows build and CUDA libraries selected](docs/images/setup.svg)

## Quick start

Download the ZIP for your system from [Releases](https://github.com/keshon/portable-updater/releases). If your platform is missing, [build from source](docs/conventions.md#build-and-test).

| | Windows x64 | Linux x64 |
| --- | --- | --- |
| ZIP ending | `-windows-x64.zip` | `-linux-x64.zip` |
| Place beside the app folder | `updater.exe` | `updater` |
| Set up or update | Double-click `updater.exe` | Run `./updater` |
| Preview, settings and rollback | `.\updater.exe --menu` | `./updater --menu` |
| Update this tool | `.\updater.exe --self-update` | `./updater --self-update` |

1. Close the app. Put the updater **beside** the folder you want replaced. If the program lives in `llama/`, keep the updater and your models one level above it.
2. Run the updater. Check the suggested settings or paste the GitHub repository. Press **3** to choose release files. Under **6 Keep**, list local files inside the app folder you want to carry over. **Other files there may be overwritten or removed.**
3. Choose **Save & update** or press **S** to save only. Next time, run the same executable to update.

By default, only the updater and `updater.json` stay beside your app. Downloads are temporary. To keep one version for rollback, enable **Menu → Storage → Keep previous version** before updating.

## What an update looks like

**Download.** For llama.cpp, the updater fetches the main build and its CUDA libraries from the same release. The left panel tracks the current file. The right panel shows the destination and both archives.

![Downloading the second of two llama.cpp archives](docs/images/download.svg)

**Review.** On the first update of an existing installation, check what will disappear. In this example, PCSX2 has a local file called `local.ini`. To keep it, press **S** and add it to **6 Keep** before trying again.

![PCSX2 review showing one local file that the update would remove](docs/images/review.svg)

These screens use sample data rendered by the TUI. [See how review and approval work](docs/running.md#updates-and-review).

## Supported apps

For llama.cpp, start with [Windows CUDA 13.5](examples/llamacpp.json) or [Linux CPU](examples/llamacpp-linux.json). Both platforms accept custom GitHub rules for ZIP, 7z and tar.gz packages. See [first run](docs/running.md#first-run) for requirements.

<details>
<summary>More built-in Windows templates</summary>

| Application | Settings |
| --- | --- |
| Blender | [blender.json](examples/blender.json) |
| DuckStation | [duckstation.json](examples/duckstation.json) |
| KoboldCpp (CUDA) | [koboldcpp.json](examples/koboldcpp.json) |
| PCSX2 | [pcsx2.json](examples/pcsx2.json) |
| RPCS3 | [rpcs3.json](examples/rpcs3.json) |
| Cemu | [cemu.json](examples/cemu.json) |
| Xenia | [xenia.json](examples/xenia.json) |
| Dolphin | [dolphin.json](examples/dolphin.json) |
| shadPS4 | [shadps4.json](examples/shadps4.json) |
| DOSBox Pure Unleashed | [dosbox-pure.json](examples/dosbox-pure.json) |

The shadPS4 template updates the emulator core in the configured version directory. Its launcher GUI is separate.

</details>

## Documentation

- [Windows and Linux roadmap](docs/cross-platform.md)
- [Running](docs/running.md) - setup, configuration, ordinary use, storage and troubleshooting.
- [Update the updater itself](docs/running.md#update-portable-updater) from **Menu → Update Portable Updater**.
- [Architecture](docs/architecture.md) - components, update flow, state ownership and recovery.
- [Conventions](docs/conventions.md) - development, extension rules and verification.
- [Two-file product contract](docs/product-direction.md), [architecture review](docs/simplification.md) and [migration plan](docs/migration-plan.md) for the first release.

## License

[MIT](LICENSE), copyright 2026 Innokentiy Sokolov.
