# Architecture

One native executable per installation serves both the Bubble Tea interface and the CLI. Both call the same engine for one installation.

| Component | Responsibility |
| --- | --- |
| `internal/app` | Select interactive or unattended operation and locate the adjacent JSON. |
| `internal/setup` | Match local executables and required files to embedded [examples](../examples). |
| `internal/tui` | Keep edits separate from saved settings, explain the focused row, review changes and confirm destructive actions. |
| `internal/config` | Validate schema 4, resolve paths and atomically replace settings and generated state. |
| `internal/release`, `internal/download` | Resolve GitHub, Forgejo and JSON feeds, pin assets and verify downloads. |
| `internal/updater` | Plan changes, prepare one replacement tree, preserve local data and coordinate recovery. |
| `internal/platform`, `internal/files` | Platform-specific folder identity, locking, process guards, archive limits and path checks. |
| `internal/selfupdate` | Verify a release and hand off to the staged executable. |

## Storage lifetime

At rest the default installation has `updater.exe` (Linux: `updater`) and `updater.json`. Policy and installed evidence share the JSON. An explicit rollback copy and requested backups are independent. Console output stays in the terminal.

The engine locks the installation by Windows volume and directory file ID. A named mutex disappears when its last handle closes. Linux uses device and inode for identity and an advisory flock on an open directory descriptor. A separate lock protects reviewed downloads while the TUI waits for approval. Each preparation uses a private directory on the installation volume. Moving the selected unpacked subtree into the candidate avoids a second full copy. The engine cleans temporary data on return. A later launch can reclaim interrupted work in the installation and configured download folders using ownership records and directory identities.

## Atomicity and crash recovery

A JSON write serializes the whole document, writes a unique sibling, syncs and closes it, then rechecks the configuration seen by the caller. Windows MoveFileEx publishes the replacement with write-through. Linux uses renameat2 with RENAME_NOREPLACE for first creation, rename for replacement and fsync on the parent directory. First creation refuses an existing file. Other updater processes share the same lock. An unrelated editor does not participate in this protocol. Close the updater before editing by hand.

Neither platform can atomically replace two directories and a JSON file in one operation. [The swap protocol](../internal/updater/commit.go) coordinates them.

1. Before moving either directory, save a pending record with the runtime path, incoming and outgoing directory identities, matching receipts and any older rollback copy.
2. Rename the live tree to the outgoing path. Rename the checked incoming tree to the live path.
3. Check identity and installed files. Commit the new receipt, rollback selection and cleanup obligation together. Check the saved document before reclaiming the displaced tree.
4. Remove only copies approved for cleanup. Clear the pending record last. A failed cleanup can be retried.

| Observed state after interruption | Recovery |
| --- | --- |
| Original directory still live | Keep its receipt and discard the unused update candidate. A cancelled restore keeps the saved copy. |
| Live path missing after the first rename | Check both identities and put the displaced tree back. |
| Incoming tree live after the second rename | Verify the new state and finish the commit. |
| Commit recorded, cleanup incomplete | Retry cleanup without swapping again. |
| Conflicting or replaced directories | Stop and preserve the available copies. |

[Process-exit tests](../internal/updater/commit_test.go) cover update and rollback at the rename boundaries. They simulate process death on Windows and Linux. Physical power loss, faulty storage and arbitrary third-party writes are outside that evidence.

## Archive links

The tar.gz reader limits file contents, entry count and decompressed stream size. It finishes writing regular files and checks the gzip trailer before creating links. On Linux, only sibling shared-library names ending in .so or numeric suffixes are eligible. Each chain must reach a regular file within 16 hops. The updater never writes through a library link. Receipts hash the immediate link target separately from the contents of its destination, so changing a link affects approval even if the bytes are identical. ZIP, 7z, personal backups and Keep still reject symlinks.

## Self-update

[Self-update](running.md#update-portable-updater) selects the stable GitHub release of `keshon/portable-updater`. The archive must match the tag and platform exactly, either `portable-updater-vX.Y.Z-windows-x64.zip` or `portable-updater-vX.Y.Z-linux-x64.zip`. The TUI rechecks the approved tag, size and digest before downloading.

Under the installation lock, the updater stages a private `updater.self-*` directory beside the running executable. It checks the archive against GitHub's SHA-256, then verifies the native executable format, x64 architecture, Go entry point and reported version. Both paths recheck the original and candidate hashes before replacement. Only interactive updates reopen the menu with the absolute settings path.

- **Linux** checks the running file identity via `/proc/self/exe`, syncs the candidate, replaces the executable with a same-filesystem rename and syncs the directories. It cleans staging and releases the lock before the terminal is restored and the new process image starts via exec.
- **Windows** starts the staged executable as a helper. It waits for the lock and uses `MoveFileEx` with write-through. The parent can exit before replacement finishes. A failed handoff can leave the staged executable for inspection.
