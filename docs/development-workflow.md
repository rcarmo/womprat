# Native UI changes and releases

Use this runbook when changing desktop behaviour or preparing a release. [AGENTS.md][agents] defines the mandatory routing, certificate, scratch-path and profiling rules. Historical measurements belong in release verification reports; this file records the repeatable workflow.

## Commit identity

Use Rui's GitHub noreply identity for both author and committer. Do not copy an identity from old commits or use a personal email address. Before committing:

```bash
git config user.name 'Rui Carmo'
git config user.email '392683+rcarmo@users.noreply.github.com'
git config --global user.name 'Rui Carmo'
git config --global user.email '392683+rcarmo@users.noreply.github.com'
git var GIT_AUTHOR_IDENT
git var GIT_COMMITTER_IDENT
```

Both effective identities must use that name and address. Environment overrides can defeat Git configuration; stop and correct them if these checks disagree. After committing, inspect the stored author and committer before pushing:

```bash
git log -1 --format='%h%nAuthor: %an <%ae>%nCommitter: %cn <%ce>'
```

Keep published history intact. Changing configuration does not anonymise older commits, and correcting identity alone does not authorise rewriting them. Use merge/pull with `--no-rebase`; never rebase.

## Reproduce the user's path

Record the platform, architecture, package/version, keyboard layout, focused view and action that failed. Check the existing Go tab manager and platform host before introducing another abstraction. A shell rendered in Chromium, a guittest build and a shipping AppImage exercise different paths.

For shortcuts, test page focus, address-bar focus, terminal focus and the Settings iframe. DOM keyboard events do not bubble out of an iframe, and JavaScript focus cannot replace GTK/native window focus. Recognise shifted symbols, physical key codes and keypad variants without consuming AltGr/composition events. Terminal Ctrl-only chords belong to the remote shell; application zoom uses Ctrl+Shift. Verify zoom from viewport/font changes, not merely that a handler fired, and check reset, bounds and inactive-tab isolation.

For startup and tabs, deliberately delay hydration while opening, selecting and closing tabs. A late snapshot must neither overwrite live state nor resurrect closed tabs. Test session restoration across separate processes with restore enabled, disabled and master-locked; lazy recreation of an already registered view is not a restart test.

## Choose the test that proves the change

Source `scripts/paths.sh` before direct project commands. Makefile recipes resolve it automatically. Use the existing targets rather than ad-hoc home caches or test homes:

| Check | What it establishes |
| --- | --- |
| `make frontend-test` | Fast shell/state regressions; no native engine |
| `make zoom-test` | Real Chromium keyboard input, xterm, Settings and injected bridge; no native Windows UI |
| `make verify` | Frontend bundles/tests, host Go tests, Windows vet and both Windows compile targets |
| `make test-race` | Host Go race checks |
| `make test-webview2` on native Windows | COM binding contracts for that architecture |
| `make linux-release-check` | Required release hooks exist as regular files; no package acceptance |
| `make linux-appimage` | Shipping package and separate native fixtures under Fedora acceptance; see [the Linux contract][linux-ci] |

A focused regression can diagnose a broad-suite failure. Keep the broader failure visible until resolved; a focused pass does not make the broad suite pass. Wait on observable ready state rather than timing-only sleeps. Use bounded process/readiness/shutdown waits, print the failing stage and collect only the diagnostics needed to explain it. Poll hosted runs at useful intervals rather than repeatedly fetching unchanged status.

Windows ARM64 and AMD64 need native ABI tests for new COM calls, especially floating-point parameters. Cross-compilation and Wine are supplemental checks. The zoom setter uses XMM1 on Windows AMD64 and D0 on ARM64; Go's integer syscall arguments alone do not satisfy the ARM64 float ABI. Keep HRESULT, invalid-input and receiver/argument tests alongside the binding, and retain the architecture-specific release CI jobs. Passing COM contracts does not establish native UI keyboard behaviour.

## Test the shipping filesystem and sandbox

Run the actual AppImage as a normal user before calling the package verified. Keep `guittest`, profiling tags and direct-dial overrides out of release build flags. Separate dependency auditing from test-tool installation so host GTK/WebKit cannot hide missing bundled dependencies.

Fedora Atomic can use `/opt -> /var/opt` or `/opt -> var/opt`. Mount the resolved directory in the private namespace and check re-exec against the canonical path. CI must preserve normal-directory and both symlink cases, arguments, one payload execution and the outer filesystem. Place the mounted Go toolchain outside `/opt`; otherwise the test changes its own toolchain mount. Host Mesa/graphics libraries need a compatible host C++ runtime, so do not reintroduce bundled libstdc++/libgcc without repeating the ABI audit.

Keep WebKit's sandbox enabled. A development host that denies user-namespace maps is a reported host limitation, not permission to run GUI acceptance as root or skip it. The outer disposable Fedora container can supply namespace capability while the GUI stays unprivileged. Scope CAP_PERFMON to the CPU collector and verify its child GUI has no effective capabilities; never lower host sysctls for a green run.

## Profile, analyse and dispose

Follow the lifecycle rule in [AGENTS.md][agents]. Ordinary development checks need not profile every run; pre-release checks capture CPU and allocation behaviour, investigate material outliers and remeasure equivalent workloads after tuning. Use `make ... PROFILE=1` where supported. Inspect Go cumulative CPU, alloc_space and alloc_objects, and name profiler/test-fixture costs separately from application costs.

Run heaptrack with `--record-only`, then `heaptrack_print`; its default analysis GUI can keep CI waiting after the application exits. Accept nonempty `.gz` and `.zst` captures. Inherited perf can include WebKit subprocess CPU, but sandboxed helpers may scrub heaptrack preload. State that allocation boundary. Empty CPU captures, live heap snapshots and short startup workloads do not establish CPU performance, allocation history and steady-state behaviour respectively.

Profiles uploaded with one-day retention are temporary analysis inputs. Review failures as well as successes. Once analysis/comparison finishes, delete local raw captures, matching test binaries, traces, extraction trees and disposable logs; delete the corresponding remote profile artifacts too. List artifacts by run and delete only the reviewed profile IDs:

```bash
gh api "repos/rcarmo/womprat/actions/runs/$RUN_ID/artifacts" \
  --jq '.artifacts[] | {id,name,size_in_bytes}'
gh api --method DELETE "repos/rcarmo/womprat/actions/artifacts/$PROFILE_ARTIFACT_ID"
```

Do not delete release artifacts, installed dependencies or files owned by active jobs. Retain concise workload/revision/toolchain, results, before/after measurements and coverage limits. Never move raw data into reports to evade cleanup.

## Release and verify public downloads

Publish only with Rui's authorisation. Prepare the version and `docs/releases/v<version>.md`, run relevant pre-release checks, commit with the verified noreply identity and publish a clean primary branch. On the Piclaw workspace host, use the shared authenticated push targets:

```bash
version='X.Y.Z' # Replace with the authorised release version.
test -n "$GITHUB_PICLAW_BOT" && make -f /workspace/Makefile github-push REPO=/workspace/projects/womprat
git tag -a "v$version" -m "Womprat v$version"
test -n "$GITHUB_PICLAW_BOT" && make -f /workspace/Makefile github-push-tag REPO=/workspace/projects/womprat TAG="v$version"
```

Replace `X.Y.Z` before running. The shared Makefile is a local publishing helper, not a CI dependency; other hosts use their authorised GitHub credentials. Never print tokens or embed them in remote URLs.

Check that the tag resolves to the intended commit and that the release run uses that tag/ref. A `[skip ci]` message can suppress a push-triggered run. If that happens, explicitly dispatch the workflow against the tag and verify the resulting head SHA:

```bash
gh workflow run release.yml -R rcarmo/womprat --ref "v$version"
gh run list -R rcarmo/womprat --workflow release.yml --limit 3 \
  --json databaseId,headSha,headBranch,status,conclusion
```

For a rehearsal, use `--ref main -f version="$version" -f validate_only=true`; it must not publish. A normal publishing dispatch against main creates a manual prerelease, not the versioned tag release. Observe every job: Windows can publish independently while Linux acceptance fails, and Linux publication waits for both. Overall or single-job status alone does not prove that all expected assets exist.

After publication, download the public Windows ARM64/AMD64 binaries, AppImage and both checksum files into an isolated project run. Verify `SHA256SUMS.txt` and `LINUX-SHA256SUMS.txt`, inspect each binary with `go version -m`, and check the extracted AppRun/build flags. Verify version, commit, architecture, release status and all expected asset names against the tag. A pre-release CI artifact is not a substitute for checking the public download. Record a concise `docs/releases/v<version>-verification.md` and dispose of verification copies after use, preserving intentional release assets separately.

Never move an existing release tag or replace published assets without explicit, release-specific approval. If approval is given, record old/new refs and disclose changed hashes in the release notes. Do not assume one authorised rerelease permits another.

## Report the remaining boundary

Fixtures and offline network canaries cannot validate authenticated tsnet DNS, browsing, downloads or reconnect through a live exit node. The host's system tailscaled is not Womprat's embedded identity. Never copy real user state into fixtures or turn on host/direct dialing to replace that check. If authorised credentials or a target are missing, report the exact missing input, preserve the verified work and stop that validation path. Publication authorisation and completed live validation are separate facts.

Keep installation and everyday use in the README, protocol details in [usage][usage], and dated test results in verification reports. Add a reusable skill only when this procedure is needed across repositories; repository paths, native ABI details and release-specific contracts belong here.

[agents]: ../AGENTS.md
[linux-ci]: linux-appimage-ci.md
[usage]: usage.md
