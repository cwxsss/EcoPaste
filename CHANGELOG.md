# Changelog

## [2.0.4](https://github.com/cwxsss/EcoPaste/releases/tag/windows-v2.0.4) (2026-12-26)

### 🐛 Bug Fixes

* Fix an issue that could leave the Windows clipboard locked after a copy or paste. ([3a1a9d1f](https://github.com/cwxsss/EcoPaste/commit/3a1a9d1ff56f33ab7dba0dee658051b5f07b0a4e))
* Copy or paste immediately on a single click when double-click actions are off, and keep panel dialogs responsive to clicks. ([625e52c5](https://github.com/cwxsss/EcoPaste/commit/625e52c5c651c653804b086c3f099754453e9da5), [5b7f795e](https://github.com/cwxsss/EcoPaste/commit/5b7f795ec18cbb79293257d54b735cf4902a1431))
* Save rapid changes to the same app’s capture rules in the order you make them. ([6e8122bc](https://github.com/cwxsss/EcoPaste/commit/6e8122bc381fda42a48423af486c5d71d0129c73))

## [2.0.3](https://github.com/cwxsss/EcoPaste/releases/tag/windows-v2.0.3) (2026-12-24)

### ✨ Features

* Choose whether EcoPaste runs in the background or shows Settings when Windows starts it at login. Start Minimized at Login is on by default. ([a4639634](https://github.com/cwxsss/EcoPaste/commit/a46396349cd4b3fa9d93b69bf6c7d92529e63f4c))

## [2.0.2](https://github.com/cwxsss/EcoPaste/releases/tag/windows-v2.0.2) (2026-12-22)

### ✨ Features

* Move any copied or pasted history item to the top of the list immediately (keeping pinned items in the pinned section), even for back-to-back copies on Windows. ([26714845](https://github.com/cwxsss/EcoPaste/commit/2671484502711f32857b77d8ff8b3720ba5b7301))
* Keep a pinned panel visible when pasting, add smooth settings resize and page fade animations, cache rich previews and image sizes, and improve light-mode panel text contrast. ([26714845](https://github.com/cwxsss/EcoPaste/commit/2671484502711f32857b77d8ff8b3720ba5b7301))
* Point update checks to `cwxsss/EcoPaste`. ([26714845](https://github.com/cwxsss/EcoPaste/commit/2671484502711f32857b77d8ff8b3720ba5b7301))

### 🐛 Bug Fixes

* Snapshot Windows clipboard data before decoding HTML or images, support native PNG clipboard payloads and ANSI text fallback, improve secret detection, and fix shell file icon extraction. ([26714845](https://github.com/cwxsss/EcoPaste/commit/2671484502711f32857b77d8ff8b3720ba5b7301))

## [2.0.1](https://github.com/cwxsss/EcoPaste/releases/tag/windows-v2.0.1) (2026-12-19)

### ✨ Features

* Add Windows platform support: EcoPaste now runs natively on Windows with its clipboard panel, settings, history groups and search, rich previews, notes, source app rules, sounds, backup and restore, and update checks ([#1497](https://github.com/ayangweb/EcoPaste/pull/1497))

### 🐛 Bug Fixes

* Save WebDAV connection settings before testing or syncing, report failed connections correctly, and protect existing backups if the remote index cannot be read. ([e6757258](https://github.com/cwxsss/EcoPaste/commit/e675725863bc863b3812f83c013665c37c21f920))
* fix(clipboard): preserve whitespace-only clipboard content ([e13f4629](https://github.com/ayangweb/EcoPaste/commit/e13f4629183427b7d7dd87e764300035913d1a94))

## [2.0.0](https://github.com/ayangweb/EcoPaste/releases/tag/v2.0.0) (2026-12-15)

EcoPaste 2.0.0 is a ground-up rewrite as a native macOS app built with Go, NSGo and AppKit. The core clipboard workflow is unchanged; the interface, rendering and system integration are new.

### ✨ Features

* Rebuild the app with Go, NSGo and AppKit, dropping the WebView and web UI stack ([d7e3113](https://github.com/ayangweb/EcoPaste/commit/d7e3113d1502419919e6e8bcb567dd59e2c8e3a9))
* Replace the web interface with a native panel: translucent materials, card-based history rows, a separate category bar holding All, Favorites and groups, and a filter menu for content types ([ef10a84](https://github.com/ayangweb/EcoPaste/commit/ef10a844a2cd1d396432dc73e265ad564a9a6bf5))
* Add a native preview popover anchored to the selected row, so plain text, rich text, images and files can be previewed without leaving the panel ([753010c](https://github.com/ayangweb/EcoPaste/commit/753010c1545379c900328c070875c675aac80d4f))
* Add a native settings window with sidebar navigation and six pages: General, Appearance, Clipboard, Interaction, Data and About ([ff500ab](https://github.com/ayangweb/EcoPaste/commit/ff500ab9de93593dd7fbb4744760493735adc622))
* Unify success, warning, error and loading feedback in native notice cards that stack and expand on hover ([b9506ebc](https://github.com/ayangweb/EcoPaste/commit/b9506ebc019cdf2bb4c70c845529698d954c2fa7))
* Give each app its own clipboard rules, combining options such as Don't Capture, Copy as Plain Text, Paste as Plain Text, Skip Sensitive Content and Disable Panel Shortcut ([c51a163](https://github.com/ayangweb/EcoPaste/commit/c51a163372485f0cb1c4f2a64939bea6dc56e5a2))
* Hand update checks to Sparkle, with EdDSA-signed appcasts and the standard macOS update flow ([f7b96ad](https://github.com/ayangweb/EcoPaste/commit/f7b96ad1db04ce0802d115138d8fc47a738d9bf0))

### ⚠️ Upgrade Notice

* EcoPaste 2.0.0 requires macOS 13 Ventura or later and ships as separate Apple Silicon (arm64) and Intel (x86_64) builds.
* Windows and Linux are not part of 2.0.0; both are planned on the same native architecture in a later release.
* On first launch, history (including groups), settings and app exclusions from a released 1.x install are imported automatically; the old database is archived in the data directory. Old `.ecopastebak` backups and saved window state are not imported.
* Several 1.x settings and actions were removed or replaced by fixed behavior: per-type capture switches and capture order, the hover toolbar, middle-click actions, forced plain-text paste, and settings search and reset.
* The build is ad-hoc signed and not notarized. If macOS blocks the first launch, allow it in System Settings → Privacy & Security → Open Anyway.
* Accessibility permission is required for pasting, and Full Disk Access is only needed to preview image files stored on disk.
