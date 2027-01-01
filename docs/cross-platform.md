# Windows and Linux roadmap

Windows x64 and Linux x64 share the Go engine, terminal UI, configuration and approval rules. Each app has its own updater and settings.

## Current scope

Stages 1–5 cover native x64 builds, app updates, rollback and self-update. The [Linux lifecycle test](../internal/updater/lifecycle_linux_test.go) checks local ZIP updates and rollback. See [running the updater](running.md) for platform requirements.

## 1. Build and CI

Run tests, vet and a native build on both GitHub runners for every push and pull request. Smoke-test both extracted packages. Run Linux checks on Ubuntu with CGO disabled. A cross-build alone cannot verify locking, permissions or rename behavior.

## 2. File operations and recovery

Move platform calls behind narrow functions in internal/platform. On Linux use an advisory directory lock, device and inode for identity, available blocks for space checks, and same-filesystem renames. Sync the parent directory after publishing the JSON. Reject a destination that appears during a no-replace operation. Check running binaries via /proc.

Acceptance requires tests for concurrent access, changed settings, interruption during a swap and rollback. Validate on a local filesystem. Network mounts, containers with restricted /proc and power loss require separate testing.

## 3. Native archive installations

Start with custom GitHub ZIP and 7z rules and SHA-256 receipts. Filter built-in settings by platform. Preserve executable permissions without special bits. Keep Windows executable unpacking and PE version detection on Windows. Verify setup, preview, approval, installation, repeat check and rollback using disposable local fixtures. Test case distinctions and reject unsafe links.

## 4. Linux release formats and discovery

The [Ubuntu smoke test](../cmd/smoke/llama-linux.sh) exercised the official CPU builds b13879 → b13880 → b13879. It checks server versions, unchanged preview, repeat update, file hashes, modes, link targets and cleanup. [Run log](https://github.com/keshon/portable-updater/actions/runs/53140670204).

Additional upstream packages and interactive testing with long Unicode paths remain useful follow-ups.

## 5. Distribution and self-update

Both native jobs test an extracted ZIP with a quick start and licenses. Linux packages preserve execute permissions. A local HTTPS fixture exercises self-update on both systems. The [release workflow](../.github/workflows/release.yml) combines checksums and publishes both archives together on a tag push.

## Deferred

AppImage support is deferred. The current model replaces an application directory. Single-file applications need separate rules for user data and rollback.
