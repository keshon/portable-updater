![Portable Updater](docs/images/readme-banner.png)

# Portable Updater

Portable Updater checks for new builds of portable apps, downloads the release files you chose and replaces the application folder. Set it up once per app. After that, double-click `updater.exe` to update.

![llama.cpp setup with the Windows build and CUDA libraries selected](docs/images/setup.svg)

## Linux preview

The Linux x86-64 preview recognizes [llama.cpp for Ubuntu CPU](examples/llamacpp-linux.json) and accepts custom GitHub rules for tar.gz, ZIP and 7z archives. See the [Linux setup guide](docs/running.md#linux-preview). Self-update is currently Windows-only.

## Quick start on Windows

1. Build with `build.cmd` on Windows x64 or extract `updater.exe` from the release ZIP.
2. Put it in the parent directory of the application files. For example, put it beside the `llama` folder containing `llama-server.exe`.
3. Close the application and double-click the updater. Check the detected settings. Press **3** to inspect GitHub files, **S** to save only or **Enter** on **Save & update** to save and update.
4. Next time, double-click to update. Use `updater.exe --menu` to preview, change settings or restore the previous runtime.

By default the updater leaves two files beside your application folder.

```text
llamacpp/
  updater.exe
  updater.json
  llama/
    llama-server.exe
```

The JSON contains your settings and a record of the installed files. Temporary downloads go to Windows TEMP. Open **Menu → Storage** to change that location or keep one previous version for rollback. Extra backups are optional. **Keep** lists the files you want to carry into every update. Everything else in the application folder can be replaced.

This build uses schema 4. Finish any interrupted update with the original build before setting up a new installation. See [running the updater](docs/running.md) for the switch from older development builds.

## What an update looks like

**Download.** For llama.cpp, the updater fetches the main build and its CUDA libraries from the same release. The left panel tracks the current file. The right panel shows the destination and both archives.

![Downloading the second of two llama.cpp archives](docs/images/download.svg)

**Review.** On the first update of an existing installation, check what will disappear. In this example, PCSX2 has a local file called `local.ini`. To keep it, press **S** and add it to **6 Keep** before trying again.

![PCSX2 review showing one local file that the update would remove](docs/images/review.svg)

These screens use sample data rendered by the TUI. [See how review and approval work](docs/running.md#updates-and-review).

## Included Windows settings

| Application | Settings |
| --- | --- |
| Blender | [blender.json](examples/blender.json) |
| DuckStation | [duckstation.json](examples/duckstation.json) |
| llama.cpp (CUDA 13.5) | [llamacpp.json](examples/llamacpp.json) |
| KoboldCpp (CUDA) | [koboldcpp.json](examples/koboldcpp.json) |
| PCSX2 | [pcsx2.json](examples/pcsx2.json) |
| RPCS3 | [rpcs3.json](examples/rpcs3.json) |
| Cemu | [cemu.json](examples/cemu.json) |
| Xenia | [xenia.json](examples/xenia.json) |
| Dolphin | [dolphin.json](examples/dolphin.json) |
| shadPS4 | [shadps4.json](examples/shadps4.json) |
| DOSBox Pure Unleashed | [dosbox-pure.json](examples/dosbox-pure.json) |

The shadPS4 template updates the emulator core in the configured version directory. Its launcher GUI is separate.

## Requirements

For the Windows release, use Windows x64 with an existing portable application and a writable parent folder. Close the application before updating. For KoboldCpp, review the publisher before allowing its downloaded executable to unpack the release.

## Documentation

- [Windows and Linux roadmap](docs/cross-platform.md)

- [Running](docs/running.md) - setup, configuration, ordinary use, storage and troubleshooting.
- [Update the updater itself](docs/running.md#update-portable-updater) from **Menu → Update Portable Updater** or with `updater.exe --self-update`.
- [Architecture](docs/architecture.md) - components, update flow, state ownership and recovery.
- [Conventions](docs/conventions.md) - development, extension rules and verification.
- [Two-file product contract](docs/product-direction.md), [architecture review](docs/simplification.md) and [migration plan](docs/migration-plan.md) for the first release.

## License

[MIT](LICENSE), copyright 2026 Innokentiy Sokolov.
