# Two-file transition

The default installation now uses one executable (`updater.exe` on Windows or `updater` on Linux) and `updater.json`. [Running](running.md) describes the available controls. The [product direction](product-direction.md) also lists longer-term options.

| Stage | Implementation and evidence |
| --- | --- |
| Measure | [Initial inspection](simplification.md) and disposable fixtures for KoboldCpp, llama.cpp and PCSX2. Full peak measurements across real volumes remain open. |
| One installation model | Schema 4 stores settings, installed file hashes, optional rollback evidence and temporary recovery state. Examples are embedded. The nested loader, wizard, proposal writer, launcher templates and distribution copies of schemas are gone. |
| Private workspaces | System TEMP, portable and custom download parents. A private application-volume directory handles unpacking. The TUI retains downloads during review. Directory identity and locks protect cleanup. |
| Commit and recovery | One synced JSON writer and a directory lock. [Crash tests](../internal/updater/commit_test.go) cover update, rollback and repeated relaunch on both systems. [Windows tests](../internal/updater/commit_windows_test.go) also cover a blocked JSON commit and a locked displaced file. |
| Storage | Off by default for previous versions and extra backups. The menu controls download location, retention of one version and explicit deletion. Optional timed expiry, persistent cache and log export remain outside this build. |
| Distribution | Versioned Windows and Linux x64 builds, ZIP with executable, start guide and licenses, extracted smoke test in a path with spaces. Self-update verification uses a local HTTPS release fixture. |

## Further release checks

- Measure actual high-water marks on two volumes during a large update. Test full disks, inaccessible custom parents and junctions with disposable data.
- Exercise the built version on disposable copies of each supported application before release. Local HTTP fixture tests do not establish current upstream packaging.
- Test sudden power loss separately from process exit. Never remove an ambiguous directory solely because its name looks temporary.
