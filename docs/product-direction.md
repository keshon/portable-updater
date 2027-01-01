# Product direction

The [operating guide](running.md) describes the current build. The [transition checklist](migration-plan.md) distinguishes working features from future options.

## Two files at rest

Keep Go, Windows and Linux x64, Bubble Tea and one executable per installation. A user who accepts the defaults should be able to identify, move and remove the entire updater by looking at two files beside the application directory.

```text
koboldcpp/
  updater.exe  (Windows) or updater (Linux)
  updater.json
  extracted/
```

The two-file limit covers updater-owned files after setup, checking, preview exit, installation, cancellation, handled failure and completed recovery. It also covers self-update after replacement finishes. Existing application files, models and saves belong to the user. No permanent service directory, installed helper, shared database, registry entries, background tasks or implicit downloads folder.

An unconfigured executable may stand alone. Cancelling first setup writes nothing. A crash or blocked cleanup may leave a temporary journal and working files. Report the exact outstanding paths and recover on the next launch. Never call an incomplete cleanup a clean exit. Explicitly retained files are the only other exception.

## What users do

1. Place the executable beside an existing application folder. One editable summary shows suggested rules and their origin. An unrecognized installation starts with a repository. No profile names to memorize.
2. Check the build, companions, replaceable directory and Keep paths. Save only or save and update. Keep personal data outside the replaceable directory wherever possible.
3. Double-click to update. Keep the existing menu, settings and unattended commands for explicit operations. Review unexpected changes. Hold the selected GitHub release through approval. A compatible earlier build requires an explicit choice.
4. Show the outcome, cleanup status and actual rollback availability. Short automatic close applies to clean success only. Explain how to retry or recover after an error.

Keep Gektor Modern styling, inline edits and fixed keyboard hints. Show storage controls in the menu without adding a setup step. Before downloading, show expected storage by volume where known. Distinguish download size from peak space. Show the actual retained size and location after the operation.

## Defaults and exceptions

| Item | Default | User control |
| --- | --- | --- |
| Downloads and scratch | Unique operation directory in system TEMP | System, portable or custom location |
| Candidate and displaced runtime | Same volume as the application, temporary | Engine chooses a safe location for renames |
| Download cache | Off | Future option for a bounded persistent cache |
| Previous version | Off | Keep one previous version. Seven-day expiry is a future option. |
| User data snapshots | Off | Explicit sources and destination, separate from runtime retention |
| Diagnostics | Terminal only | Log export is a future option |

A custom path designates a parent. Only the updater-created child belongs to an operation. Never clear a shared parent. A portable location uses relative paths. Refuse an unavailable custom location with an actionable message.

**Rollback is optional. Recovery is mandatory.** With rollback off, keep the old directory until the new runtime and its recorded state are committed and verified. Only then reclaim it. With rollback on, retain a single verified previous runtime and its matching state. Never include requested snapshots in general cleanup.

## Scope

No backward compatibility with unreleased formats. A clean setup is the transition path. Never import or erase old service directories implicitly. Detect an unfinished old transaction and direct the operator to recover it with the original build before starting fresh. No dual writers, legacy wizard or migration utility in the release.

Measure stripped executable size, JSON size, peak scratch use and retained bytes separately. Optimize measured costs before revisiting the language choice.
