# Development conventions

## Linux development

On Linux amd64 run `CGO_ENABLED=0 go test -timeout 2m ./...`, `go vet ./...` and `CGO_ENABLED=0 go build -trimpath -o updater ./cmd/portable-updater`. CI runs the same native checks and starts the binary with `--version`. Keep OS-specific calls in files ending in _linux.go or _windows.go.

### Real llama.cpp test

Run [Real llama.cpp Linux cycle](../.github/workflows/llama-linux.yml) manually on a disposable Ubuntu runner. It downloads and runs two official CPU builds without loading a model. The [script](../cmd/smoke/llama-linux.sh) pins their names and SHA-256 digests. When the target leaves the 30 recent GitHub releases, refresh both tags, hashes and expected build numbers together. Routine CI uses local fixtures and does not depend on these releases.

## Windows build and checks

Use a patched Go toolchain on Windows x64. The module language floor is Go 1.26; `go.mod` recommends Go 1.27.4, which Go can download automatically. Dependencies are pinned in `go.mod` and `go.sum`. Run these commands from the repository root:

```cmd
build.cmd
build.cmd check
```

The default command builds `updater.exe` with `CGO_ENABLED=0`. `check` runs vet, compilation and tests. `build.cmd test` runs tests; `build.cmd fmt` formats Go sources. The direct executable build is:

```cmd
go build -trimpath -ldflags="-s -w" -o updater.exe ./cmd/portable-updater
```

[Windows CI](../.github/workflows/test.yml) runs `go test -timeout 2m ./...`, `go vet ./...`, a vulnerability scan with `govulncheck`, an executable build, packaging and an extracted-release smoke check on pushes and pull requests. Formatting is a contributor practice; that workflow has no formatting check.

## Extending support

Add one schema 4 file under [examples](../examples). Each file also serves as a built-in template. Set the exact x64 filename and any companion patterns under `rules.source`. Each pattern must match a different file from the same release. The [llama.cpp example](../examples/llamacpp.json) selects two archives.

List the executable, required build contents and any markers of an existing portable installation. Put application-local settings under `preserve`. Leave `saves` empty so the operator chooses which extra backups to make. Keep `keep_previous` off by default. Omit generated state.

Update [the installation schema](../schemas/portable.schema.json), [rule schema](../schemas/adapter.schema.json), Go validation, TUI help and operating guide together. Go validates the document directly. It does not interpret JSON Schema at runtime. Add provider protocols in `internal/release` and package handlers in `internal/updater`.

### JSON release feeds

Use `source.provider: "json-feed"` for a single release document. The [RPCS3 adapter](../examples/rpcs3.json) shows a nested object and published SHA-256; the [Dolphin adapter](../examples/dolphin.json) shows an artifact array and HEAD size lookup.

| `source.feed` field | Contract |
| --- | --- |
| `channels` | Explicit `stable`, `latest` and/or `nightly` HTTPS endpoints; undefined channels fail. `{os_version}` expands to the URL-escaped Windows version. No other placeholders are supported. |
| `version`, `updated_at` | Document-relative JSON Pointers; version is required, updated identity is optional. Selected values must be nonempty strings. `version_from_asset: true` makes only the version pointer relative to the selected artifact. |
| `asset` | Document-relative JSON Pointer to an object or artifact array; `""` selects the document root. |
| `match` | Asset-relative JSON Pointers mapped to exact string values. All predicates must match. |
| `select_latest_version` | Optional `true` ranks matching artifacts by dotted numeric `version`, requiring `version_from_asset: true`. The highest version must be unique; ties fail. Without ranking, exactly one artifact must match. |
| `url` | Asset-relative JSON Pointer to a package HTTPS URL. Its basename supplies the filename. |
| `size` / `size_from_head` | Exactly one source: an asset-relative pointer to an integer byte count, or `true` to request Content-Length with HEAD. Size must be positive and at most 2 GiB. |
| `sha256` | Optional asset-relative pointer to 64 hexadecimal digits. Required unless `source.checksum` explicitly permits an unpublished digest. When declared, a missing or malformed value fails even with that policy. |
| `allowed_download_prefixes` | Nonempty list of HTTPS directory URLs ending in `/`. The selected URL must begin with one. This constrains the initial URL; HTTPS redirects use the shared client policy. |

Pointers use JSON Pointer escaping (`~0` for `~`, `~1` for `/`) and numeric array indices. They are selectors, not expressions or scripts. JSON-feed definitions cannot also contain repository, host or asset-pattern fields. Keep each upstream URL, channel mapping, field name and artifact predicate in its adapter.

Ordinary tests use fixtures. To resolve the official RPCS3, Dolphin and Blender feeds without downloading packages, set `PORTABLE_UPDATER_LIVE_TEST=1` and run `go test -v -run TestJSONFeedOfficialLive ./internal/release`. These opt-in tests require network access and do not validate an installed application.

## Verification for changes

Use disposable fixtures. Check cancellation, stale settings, an interrupted swap, a locked JSON file, cleanup after failure and a second launch. Verify protected files by content. For changes to the UI, exercise the keyboard flow in both narrow and wide layouts. See [the architecture](architecture.md) for the commit protocol.

## Release packaging and demos

Build a versioned executable from the repository root, then package it:

```cmd
go build -trimpath -ldflags="-s -w -X=github.com/keshon/portable-updater/internal/app.Version=v0.1.0" -o updater.exe ./cmd/portable-updater
go run ./cmd/package -version v0.1.0
```

Set `CGO_ENABLED=0` for release builds. The packager verifies the executable entry point and reported version before writing a ZIP, `SHA256SUMS.txt` and release-note text under ignored `dist`. It refuses to overwrite an existing ZIP. Use a fresh output directory with `-out` for another candidate build.

The [release workflow](../.github/workflows/release.yml) tests, vets, scans vulnerabilities, builds, packages and verifies the extracted ZIP on Windows. A `v*` tag publishes a GitHub release from that tag after checks pass. Manual dispatch builds an artifact only. Confirm the source revision, archive contents, checksum and extracted executable's version before publishing a tag. Test first-time setup from an extracted archive as well as updating an existing container.

README examples should show actual console output or direct recordings of the application. Do not render logs inside an invented interface. Keep verification summaries separate from program output, and distinguish captured output from manual annotations.

Run the same extracted-release check locally after packaging:

```cmd
go run ./cmd/smoke -archive dist/portable-updater-v0.1.0-windows-x64.zip -version v0.1.0
```

The smoke check extracts the ZIP, verifies version and help, creates an installation with the production settings writer and invokes the packaged executable in a path containing spaces. It checks the original file hashes and exact top-level entries. Keyboard setup and crash recovery have separate tests.
