# Architecture review for the first release

The [product contract](product-direction.md) is the target. The initial inspection predates the operation directory change. The disposable tests below track implementation progress.

## Where the space went

A read-only inspection of a KoboldCpp v1.127.1 installation found a completed `verified_current` journal. The live runtime, unpacked runtime and candidate each had 1,310 files matching the installed SHA-256 manifest. The log reported an already current installation. No previous runtime was recorded.

| Additional allocation | MiB | Cause |
| --- | ---: | --- |
| Download cache | 661.01 | Verified executable kept for reuse |
| Executable unpack workspace | 1,093.16 | Extractor output left behind |
| Staged directory | 1,093.16 | Second copy prepared for replacement |
| Total before log and metadata | 2,847.33 | About 2.78 GiB retained after a no-op |

These are logical file sizes from one run. A single unpack plus download would account for about 1.71 GiB before extractor scratch, volume transfers, preservation and other costs. This is a measurement hypothesis, not a guaranteed peak. The local stripped executable measured 11,265,536 bytes. Switching implementation language would leave the three allocations above unchanged.

## Disposable storage tests

Run `go test ./internal/updater -count=1 -v -run 'Test(KoboldStorage|PCSX2Storage|CompanionArchivesAreOneTransaction|ScratchOwnership)'` on Windows x64. These tests run against local HTTP servers in Go test directories. The KoboldCpp fixture uses the test binary as both the download and simulated extractor output. The provider is a stub. Its call count measures release resolutions. One payload can require many HTTP range requests.

| KoboldCpp scenario | Original work bytes at return | After operation cleanup |
| --- | ---: | ---: |
| Adopt matching runtime | 30,568,008 | 0 |
| Standalone preview | 30,568,008 | 0 |
| Extractor reports failure after writing the executable | 20,378,696 | 0 |
| Cancel at comparison | 30,568,008 | 0 |

The original payload was 10,189,312 bytes in 39 range requests. The payload size varies with the test build. Comparison now sees the download and one unpacked tree. A second verified run makes zero payload requests. These measurements cover logical bytes under the engine work directory. They exclude the live application, state JSON, front-end logs and any short-lived allocations between checkpoints. Whole-volume peaks remain unmeasured.

The llama.cpp-style two-archive test checks that approval performs zero additional HTTP requests. TUI review retains verified downloads and rebuilds the candidate on approval. Dismissal releases the downloads. The PCSX2 fixture checks hashes for the launcher, configuration, portable marker, save, memory card and executable. Its work directory held 0 bytes after preview, 28 after install and 27 after rollback. Previous or rejected builds and requested snapshots still account for retained data.

The stripped Go Windows x64 build grew from 11,265,536 to 11,299,328 bytes. The baseline had 30 linked dependencies from [go.mod](../go.mod). Reproduce with `go build -trimpath -ldflags="-s -w" -o updater.exe ./cmd/portable-updater` and `go version -m updater.exe`. The largest baseline compiler archives from `go list -deps -export` were runtime (12,393,380 bytes), x/sys/windows (6,272,410), net/http (5,646,772) and crypto/tls (4,907,562). Compiler archive sizes include intermediate data and cannot be summed to estimate executable size.

## Decision

Keep Go and one executable. The two-file implementation embeds the recovery record in `updater.json`. [Architecture](architecture.md) describes the commit sequence and [the transition checklist](migration-plan.md) tracks verification. The figures above describe the initial inspection and intermediate fixtures. The current download location can be on a different volume from the extracted build.
