# Windows and Linux roadmap

The first target is a native Linux amd64 executable named `updater` beside `updater.json`. Both operating systems share the Go engine, terminal UI, schema and approval rules. Each installation still owns its state. Keep Windows releases working at every step.

## Current scope

Stages 1–3 are implemented for the [Linux preview](running.md#linux-preview). The [native lifecycle test](../internal/updater/lifecycle_linux_test.go) uses a local ZIP and checks preservation, permissions, update and rollback. Stage 4 includes tar.gz and a Linux CPU template for llama.cpp. AppImage support and stage 5 are still open.

## 1. Build and CI

Run tests, vet and a native build on both GitHub runners for every push and pull request. Keep the Windows package smoke test. Run Linux checks on Ubuntu with CGO disabled. A cross-build alone cannot verify locking, permissions or rename behavior.

## 2. File operations and recovery

Move platform calls behind narrow functions in internal/platform. On Linux use an advisory directory lock, device and inode for identity, available blocks for space checks, and same-filesystem renames. Sync the parent directory after publishing the JSON. Reject a destination that appears during a no-replace operation. Check running binaries via /proc.

Acceptance requires tests for concurrent access, changed settings, interruption during a swap and rollback. Validate on a local filesystem. Network mounts, containers with restricted /proc and power loss require separate testing.

## 3. Native archive installations

Start with custom GitHub ZIP and 7z rules and SHA-256 receipts. Filter built-in settings by platform. Preserve executable permissions without special bits. Keep Windows executable unpacking and PE version detection on Windows. Verify setup, preview, approval, installation, repeat check and rollback using disposable local fixtures. Test case distinctions and reject unsafe links.

## 4. Linux release formats and discovery

The [Ubuntu smoke test](../cmd/smoke/llama-linux.sh) exercised the official CPU builds b13879 → b13880 → b13879. It checks server versions, unchanged preview, repeat update, file hashes, modes, link targets and cleanup. [Run log](https://github.com/keshon/portable-updater/actions/runs/53140670204).

Remaining work includes single-file AppImage replacement with separate user data, testing additional upstream packages, and exercising the TUI with Unicode paths and long names.

## 5. Distribution and self-update

Package an executable Linux binary with preserved mode, licenses and a quick start. Test the extracted artifact. Require a platform-specific archive name, checksum, architecture and version before self-replacement. Verify restart into the same menu and preserve other installations. Enable publishing only after native smoke tests pass. Until then Linux builds are for testing and must never fetch a Windows self-update.
