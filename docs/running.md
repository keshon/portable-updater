# Running Portable Updater

## First run

Close the app. In a writable folder, put the updater next to the directory you want to replace. Keep models and launchers outside that directory.

| llama.cpp example | Windows x64 | Linux x64 |
| --- | --- | --- |
| Updater | `updater.exe` | `updater` |
| Application | `llama/llama-server.exe` | `llama/llama-server` |
| Suggested build | CUDA 13.5 with matching libraries | Ubuntu CPU (`llama-b{build}-bin-ubuntu-x64.tar.gz`) |
| First launch | Double-click `updater.exe` | Run `./updater`. Use `chmod +x updater` if necessary. |

Start the updater. It looks for a single matching application in the immediate subfolders. If it cannot identify one, paste the GitHub repository under **1 Repository**. Use **↑↓** and **Enter** to move and edit. The right side explains the selected item. Narrow windows show help below the list.

1. For llama.cpp, check **2 Channel** and **3 Release files**. Choose the build that fits your machine. Linux GPU builds need custom rules. If the build requires companion archives, add them with **Space**. Use **P** to change the main download and **X** to clear the selection. **E** edits a filename rule. Each rule must identify one file.
2. Check **4 Destination** and **5 Executable**. The destination is the folder the updater will replace. The executable path starts inside that folder.
3. In **6 Keep**, list files or folders from the current installation that should replace the new build's defaults. Separate paths with `|`. For example, `settings.ini | config`. Do not include the application executable.
4. **7 Extra backups** copies selected paths relative to the folder containing the updater into `updater.backups/<timestamp>/` before installation. It is empty by default. These copies remain until you remove them. The combined limit is 2 GiB. Restore those files manually if needed.
5. Check **8 Required files** when switching build variants. A missing file stops installation. **9 Name** changes the heading.
6. Press **S** to save without downloading, or select **Save & update**. Cancelling first setup writes nothing.

## Updates and review

Run the updater again to check for updates. The updater compares the release and recorded SHA-256 hashes. The first run may download a matching build to establish the record. Later checks skip the download when the files match.

If GitHub has published a tag before all its files are ready, the updater can offer an earlier complete build. Accepting it applies only to this operation.

### When the updater asks for confirmation

On the first update of an existing folder, the updater has no saved record to distinguish your edits from the original files. Review any removals first. If you have customized the installation, check replacements in **View all changes** too. A clean installation into an empty folder can proceed automatically.

Later updates normally run automatically. The updater pauses if a planned change would overwrite a local edit, restore a missing file or affect a file outside the recorded build. Choose **Preview changes** from the menu to inspect a release before installing it.

| In Review changes | What happens |
| --- | --- |
| **↑↓** then **Enter** on a file | Read the full relative path. **Esc** returns to the same file. |
| **S** then **6 Keep** | Leave review to protect a path. Save and run the update again to compare with the new settings. |
| **← →** on the buttons | Switch between **Update now** and **View all changes**. |
| **View all changes** | Inspect every planned addition, replacement and removal. **Esc** returns to the summary. |
| **Update now** | Approve the entire plan, including files outside the summary. If the release or local files change, review again. |
| **Esc** on the summary | Cancel without installing. |

KoboldCpp uses a downloaded Windows program to unpack its files. The updater checks the publisher's SHA-256 before running it. The program runs with your permissions. Only approve a source you trust.

After a clean success you have three seconds to press **Space** for the menu. Use [the menu command](#command-line) to open it at any time.

## Storage and rollback

Open **Menu → Storage**. Each change saves immediately.

| Choice | Effect |
| --- | --- |
| Download folder | Leave blank for the system temporary folder (Windows TEMP or Linux TMPDIR, usually /tmp on Linux), type `portable` to use the updater folder or enter an existing absolute folder path. Only a private child is used. |
| Keep previous version | Off by default. Turn it on before installing to retain one copy. A successful update replaces the older saved copy. Turning it off takes effect on the next successful installation. |
| Delete saved copy | Shows the size and folder before confirmation. This leaves extra backups alone. |

The unpacked build needs free space on the application drive. Download size alone cannot predict the total. The old application stays in place until the new build passes its checks. The updater verifies the new installation and saves its record before removing the displaced files.

Use **R** from the menu to restore the saved version, including settings inside that folder. This consumes the saved copy. Personal files outside the application folder stay as they are. The next update can install the newer version again.

## Platform requirements

Choose a ZIP, 7z or tar.gz release with a published SHA-256 digest and a native x64 executable. Windows uses PE executables and can also run supported executable unpackers. Linux requires an ELF executable with execute permission and a local filesystem with directory locks and `renameat2`. Paths on Linux are case-sensitive. Process detection depends on visibility under `/proc`.

Linux tar.gz archives can include sibling library links such as `libllama.so → libllama.so.1`. Absolute links, links across folders, hard links and dangling links are rejected. Keep and extra backup paths must be free of links.

## GitHub API access

Public repositories work anonymously. If GitHub limits requests from a shared address, you can set `UPDATER_GITHUB_TOKEN` for the process. Use a short-lived token with read-only access. The updater sends it only to repository metadata endpoints at `https://api.github.com`, refuses redirects for those requests and never writes it to the settings file. Public release downloads do not use the token.

## Command line

Run from the folder containing the updater.

| Task | Windows PowerShell | Linux shell |
| --- | --- | --- |
| Set up or update | `.\updater.exe` | `./updater` |
| Edit settings | `.\updater.exe --settings` | `./updater --settings` |
| Open menu | `.\updater.exe --menu` | `./updater --menu` |
| Estimate download | `.\updater.exe --estimate` | `./updater --estimate` |
| Preview files | `.\updater.exe --preview` | `./updater --preview` |
| Approve preview | `.\updater.exe --approve TOKEN` | `./updater --approve TOKEN` |
| Install | `.\updater.exe --update` | `./updater --update` |
| Restore | `.\updater.exe --rollback` | `./updater --rollback` |
| Update this tool | `.\updater.exe --self-update` | `./updater --self-update` |
| Show version | `.\updater.exe --version` | `./updater --version` |

`--estimate` queries metadata. `--preview` downloads and compares the build, then prints a plan with its approval token. A separate approval command downloads again. The TUI keeps downloads available while the review is open. Add `--allow-unpack` when you consent to running an executable package. Use `--non-interactive` to suppress the TUI. A command that needs review fails instead of silently approving changes.

`--github owner/project` lists GitHub releases and assets. Add `--channel stable --runtime app --entry app.exe --asset "app-{version}.zip"` to create a new configuration after checking the release. Repeat `--asset` for additional archives. A supplied `--manifest` must point to a file named `updater.json`.

## Update Portable Updater

The TUI checks GitHub for a stable Portable Updater release once per session in the background. This request fetches metadata only. If the check fails, you can still update your application.

Open **Menu → Update Portable Updater** to see the installed version, stable version and the executable path. Press **R** to check again or **Esc** to go back. Press **Y** to download, verify and replace this copy. If the release tag, download size or SHA-256 changes after confirmation, check again. After replacement the new executable opens the menu with the same settings file.

### Standalone update

Run [the self-update command](#command-line) with the original filename. It needs no configuration. Only this executable changes. Your app, `updater.json` and other copies stay in place. Non-interactive app updates skip the self-update check.

The [latest stable release](https://github.com/keshon/portable-updater/releases/latest) must contain a ZIP for your platform. If it is missing, keep using your current copy. A development build (`dev`) can be replaced by an older stable build. Check settings compatibility first.

On Linux the command waits for replacement to finish. On Windows a helper finishes after the original process exits. Wait for **Portable Updater updated.** and check `--version`. If the helper fails, inspect the reported `updater.self-*` folder before retrying.

## Settings and recovery

The [schema](../schemas/portable.schema.json) describes the editable settings and generated fields. Leave `installed`, `previous` and `pending` to the updater. The per-file hashes explain why JSON grows with the number of files in a build. No package contents are stored in JSON.

If the updater stops during installation, keep the JSON and all temporary directories together. Close the application and start the updater again. It checks which folders actually moved and finishes recovery before another operation. If it reports a locked path, close the program using it and retry. If it cannot identify a folder safely, preserve both copies for inspection.

Older development builds used different settings. Finish interrupted work with the old executable first. Move any old `updater.json` aside, then open settings with `--settings`. Older `.updater` and `util/portable-update` directories are never imported or deleted. Check for saved versions and backups before removing them yourself.
