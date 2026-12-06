# Build Directory

Build configuration, per-platform Taskfiles and assets for Wails v3.

The structure is (build output goes to `bin/` at the repository root):

- `config.yml` — product name, identifier, version, description and dev-mode settings
- `appicon.png` — source image for the application icon
- `Taskfile.yml` — shared tasks: frontend install/build, binding generation, icons and build-asset generation
- `darwin/` — macOS `Info.plist`, `Info.dev.plist`, `icons.icns` and Taskfile
- `windows/` — Windows icon, `info.json`, manifest, NSIS installer files and Taskfile
- `linux/` — desktop entry, AppImage and nfpm packaging files and Taskfile

## Regenerating assets

Edit `config.yml` or replace `appicon.png`, then run from the repository root:

```bash
wails3 task common:generate:icons
wails3 task common:update:build-assets
```

`generate:icons` rewrites `darwin/icons.icns` and `windows/icon.ico` from `appicon.png`. `update:build-assets` rewrites the macOS plists and the Windows resources from `config.yml`. Both commands rewrite tracked files, so commit the result. `update:build-assets` also creates a `build/ios/` folder; delete it, Contrails is desktop-only.

## Building

The repository build scripts call the platform Taskfiles:

- `./buildMacOS.sh` runs `wails3 task darwin:package:universal` and writes `bin/contrails.app`
- `./buildWindows.sh` runs `wails3 task windows:build` and writes `bin/contrails.exe`
- `./buildLinux.sh` runs `wails3 task linux:build` with `EXTRA_TAGS=gtk3` and writes `bin/contrails`

Each script accepts an optional version and PostHog API key. With a version, the script stamps it into the platform assets with `wails3 update build-assets` and restores `build/` afterwards.
