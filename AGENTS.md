# Notes for coding agents

## Subsystem design and review

Before changing a documented subsystem, read its
[design reference](docs/subsystems/README.md) and verify the linked source.
When preparing or reviewing a PR, follow the same page's documentation update,
semantic change description, and review rules.

## Code standards

Write and review changes against the [code standards](docs/code-standards.md).

## Community PRs

Before reviewing a community PR, read [contributors](docs/contributors.md):
what stops a review for possible harm, what is closed unreviewed, and the
authors whose PRs are closed on sight.

## Running a local build

Build and update the local Jellytool through
[build/jellytool/run.py](build/jellytool/run.py):

```sh
python3 build/jellytool/run.py
```

This installs and launches only `/Applications/Jellytool.app`, keeps staging
bundles in `.noindex` folders, and ends old image MCP connections after copying
succeeds. Reconnect those clients after the update (Claude `/mcp`; WorkBuddy
`jellytool-image` off/on). Do not export every development build to Downloads
or open its cached bundle: those copies can create duplicate app icons.
To reopen the installed app without rebuilding, use
`python3 build/jellytool/launch.py /Applications/Jellytool.app`.
Directly launching another bundle is for an intentional portable build or an
isolated verification, not the normal update path.

Jellytool holds a single-instance lock in its data root, so `open -n` — how a
*second* instance is asked for — starts one that finds the lock taken and exits
before drawing anything. It reads as "the app will not start", and every retry
fails the same way while the build opened before keeps the lock. The launcher
ends the previous Jellytool, waits for its lock, then opens the requested
build. It requires AppKit to finish launching, the instance lock to be held,
and that PID to remain alive before reporting success. Concurrent launchers
for the same data root are rejected. An application startup failure is not
automatically relaunched; its output is saved beside the instance lock as
`jellytool-instance.launch.log` and included in the error. Only LaunchServices
error `-600` gets bounded retries. Pass arguments after `--` for Jellytool
itself (`launch.py <app> -- app`; `tray` starts it with the window hidden). Portable
builds use their own data root. See [the shell contract](docs/subsystems/gui-shell.md#local-jellytool-launches)
for the readiness checks and offline regression command.

## Building Jellytool packages to hand out

A package anyone else installs (a colleague, a user) is built with
[package-multi.py](build/jellytool/package-multi.py) for all four targets:
`darwin/arm64` and `darwin/amd64` (DMGs), `windows/amd64` and
`windows/arm64` (setups). Leaving out the Intel DMG is a missing package, not
a smaller release.

The macOS DMGs are always signed and notarized; an unsigned DMG is for a
local test only and is never handed out. This Mac has both halves, so before
building, and before ever calling a package unsigned, run:

```sh
security find-identity -v -p codesigning   # the "Developer ID Application: …" line
xcrun notarytool history --keychain-profile jellytool-notary
```

Pass the first as `--sign-identity "Developer ID Application: …"` (or set
`JELLYTOOL_SIGN_IDENTITY`) and `--notary-profile jellytool-notary`. The build
then signs Bun before packing, signs the app and DMG, notarizes, staples and
runs `spctl`; a rejected notarization fails it with Apple's log. Check the
result with `spctl -a -t open --context context:primary-signature -v <dmg>`.
If either command above finds nothing, stop and ask the owner; don't fall
back to unsigned. The Windows setups have no code-signing certificate yet.

Each target's Bun 1.4.2 is Bun's own release build, checked against the
digests pinned in `internal/plugin/bun.go` (zips) and
`internal/plugin/jellytool_bundle.go` (Windows `bun.exe`): x64 Windows takes
the baseline build, Intel macOS the plain `bun-darwin-x64`.

Build the owner-check packages into `build/jellytool/out/<version>/`, which
git ignores. `package-multi.py` refuses an output directory that already
exactly exists, so a rebuild of the same version moves the old folder aside
(or raises only the build marker's `<n>`).

Keep the filenames from `package-multi.py` when handing out or uploading packages.
See [installer filenames](docs/subsystems/gui-shell.md#jellytool-installer-filenames)
for all four names and the versioned OSS folder.

Version a package by [Jellytool's version rules](docs/subsystems/gui-shell.md#jellytool-version-numbers),
which apply from 0.1.4471: `--version MAJOR.MINOR.PATCH --build <yyyymmdd>.<n>`.
A fix or small change raises PATCH (0.1.4471 → 0.1.4472). A batch of features
or a merge of upstream magpie raises MINOR and sets PATCH to 0 (→ 0.2.0).
A build for the owner to check keeps the planned version and raises only
`<n>`. Build a version that is handed out from a committed tree, and tag that
commit `jellytool-v<version>`.

## Lessons

Before changing code, read [LESSONS.md](LESSONS.md): what recent merged
work got wrong and the rule that would have caught it.

## Built-in subscriptions that a plugin serves

These built-in subscriptions are retired. Reaching them can break their
vendors' terms, so they moved out of magpie into community OpenCode plugins,
which keeps magpie itself from being banned. Each one has a plugin that does
the same job:

| Subscription | id | Plugin (npm) | Mover |
| --- | --- | --- | --- |
| Antigravity | `antigravity` | `@magpie-community/opencode-antigravity-auth` | `internal/provider/migrate_antigravity.go` |
| Command Code | `commandcode-plan` | `@magpie-community/opencode-commandcode-auth` | `internal/provider/migrate_side.go` |
| Cursor | `cursor` | `@magpie-community/opencode-cursor-auth` | `internal/provider/migrate_side.go` |
| Devin | `devin` | `@magpie-community/opencode-devin-auth` | `internal/provider/migrate_side.go` |
| Factory | `factory` | `@magpie-community/opencode-factory-auth` | `internal/provider/migrate_factory.go` |
| Grok | `grok` | `@magpie-community/opencode-grok-auth` | `internal/provider/migrate_side.go` |
| Kiro | `kiro` | `@magpie-community/opencode-kiro-auth` | `internal/provider/migrate_kiro.go` |
| Xiaomi MiMo | `mimo-app` | `@magpie-community/opencode-mimo-auth` | `internal/provider/migrate_mimo.go` |
| Qoder, Qoder CN | `qoder`, `qoder-cn` | `@magpie-community/opencode-qoder-auth` | `internal/provider/migrate_qoder.go` |
| WorkBuddy, WorkBuddy AI | `workbuddy`, `workbuddy-ai` | `@magpie-community/opencode-workbuddy-auth` | `internal/provider/migrate_workbuddy.go` |
| ZCode | `zcode` | `@magpie-community/opencode-zcode-auth` | `internal/provider/migrate_zcode.go` |
| Zed | `zed` | `@magpie-community/opencode-zed-auth` | `internal/provider/migrate_zed.go` |

The `movers` map in `internal/provider/migrate*.go` is the source of truth.
`TestMovedBuiltinsSayTheirPlugin` fails when a mover has no notice in its
code.

### Which code actually runs

Two cases decide it:

- **Moved:** the user moved the subscription onto its plugin, from the
  editor's "Move to plugin" (or `provider.Adopt`). Its `migrations.json`
  state is `plugin` (`provider.Moved(id)`). A new user never sees a
  deprecated built-in: the Add sheet leaves one with no account out
  (`unusedSub` in app.js), so it is installed from the Plugins page. A user
  who installs the plugin themselves is moved too
  (`provider.HandOver`): at once when the built-in has no accounts, from the
  gateway's hourly loop (`KeepRetiringMoved`) when it has, unless the
  plugin is signed in under its own `-plugin` id already. Until
  then the Add sheet shows the plugin's tile only (`replacedSub` in app.js).
  Since 10-16 the built-ins are being retired: the hourly loop's
  `MoveRetiring` moves every subscription with a mover that still has
  built-in accounts, a user who moved back included, and there is no way
  back. Turning the plugin off turns the subscription off with it; removing
  it records `removed` (accounts kept with the plugin's sign-ins), and
  installing it again gives the subscription back.
- **Not moved:** the user still has accounts from the built-in: the move
  hasn't run yet, or it failed (tried again after six hours). Nothing
  serves them until it runs.
- **Retired:** the built-in's code is gone (`retiredBuiltins` in
  `internal/provider/migrate.go`; `provider.BuiltinRetired(id)`). The
  plugin serves it, moved or not. Accounts not moved yet are served by
  nothing; a line over the Providers list says so, with why and a Move
  (`providers.unmoved`, `unmovedLine` in app.js). With no row of its own,
  the Add sheet leaves it to the Plugins page (`unusedSub`). Every
  subscription in the table above is retired (10-17; Antigravity 11-15);
  gates ask `provider.PluginServes(id)` (moved or retired). Gemini CLI
  (`gemini`) and the agy agent stay built in.
- **Antigravity's plugin is withdrawn for anyone new** (the owner, 11-15:
  正在使用的继续正常，加个提示，新用户不让下载): Google bans accounts it
  sees on Code Assist through Antigravity's own client. The built-in's code
  is still in the tree, but `googleLogins` lists nothing once the plugin
  serves it, so it asks Google for nothing; the mover reads
  `googleSavedLogins`. The plugin (0.2.1, the mover's min) serves as
  before for whoever has it, and the Providers page tells them the risk
  and points to Antigravity (local agy CLI),
  `@magpie-community/opencode-agy-cli-auth`, which runs the user's own agy
  over ACP (`withdrawn` in `/api/providers`). `plugin.Add` turns it away
  for anyone who doesn't have it listed (`plugin.RefuseWithdrawn`); the
  mover installs it for the user's own accounts under
  `plugin.KeepWithdrawn`, and it left the registry. Don't offer it to
  anyone new. The built-in route's tests serve it again through
  `provider.AntigravityBuiltinForTest()` until its code is taken out
  (#6723).

The plugin does everything: sign-in, refresh, models, requests, usage and
errors. It runs in the plugin host (`internal/plugin`). The built-ins'
sign-in, models, usage and gateway translators are gone. What is left of
them in `internal/provider` (and `internal/qoder/endpoints.go`) reads the
built-in's saved accounts so the mover can carry them over. The gateway
sends every request to the plugin's fetch.

So a bug report about one of these subscriptions is usually about the
plugin:

1. Check whether the user's subscription is moved. A moved provider's row in
   `/api/providers` has `move.state == "plugin"`; the provider id is in
   `onPlugins`.
2. Fix the plugin in the community repo,
   [magpie-community/plugins](https://github.com/magpie-community/plugins)
   (`packages/<name>`, provider id = the built-in's id; checked out locally
   at `~/workspace/projects/magpie-commuity-plugins`). Publish a new version.
3. Raise the mover's `min` to that version. `keepMovedCurrent` then updates
   every moved user's plugin.

This magpie-side code still runs for moved subscriptions:

- the plugin host: `internal/plugin`, `host.js`;
- `internal/provider/plugins.go`, `plugin_usage.go` (`movedCards`) and
  `pluginsignin.go`;
- the move itself: `internal/provider/migrate*.go`;
- the GUI's plugin paths in `internal/gui/assets/app.js`: `subOf`,
  `pluginSubs` and `startPluginSignIn`.

The parity tests, `internal/gateway/plugin_*_test.go`, hold each plugin to
what its built-in did.
