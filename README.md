<h1 align="center">DvorakZ</h1>
<p align="center">
  <a href="https://github.com/zakuro9715/DvorakZ/actions/workflows/test.yaml"><img src="https://github.com/zakuro9715/DvorakZ/actions/workflows/test.yaml/badge.svg" alt="test"></a>
  <a href="https://codecov.io/gh/zakuro9715/DvorakZ"><img src="https://codecov.io/gh/zakuro9715/DvorakZ/graph/badge.svg?token=Q8h30FO6Un" alt="codecov"></a>
  <a href="https://pkg.go.dev/github.com/zakuro9715/DvorakZ"><img src="https://pkg.go.dev/badge/github.com/zakuro9715/DvorakZ.svg" alt="Go Reference"></a>
</p>

<p align="center">
  Easy and powerful keyboard customizer. Not only Dvorak.
</p>


<p align="center">
    Try it out in the <strong><a href="https://zakuro9715.github.io/DvorakZ/simulator.html" target="_blank">Simulator</a></strong>
</p>

## Usage

```powershell
go build -o dvorakz.exe ./cmd/dvorakz
```

DvorakZ looks for `config.toml`, `config.dvk`, or `config.dvorakz` next to the executable.
If more than one exists, choose one in the terminal or use `--config <path>`.
Use `--no-config` to run with an empty configuration instead.

```powershell
.\dvorakz.exe --config C:\path\to\config.toml
```

Use `--config -` to read from standard input, with `--format toml` for TOML.

Pass `--debug` to log configuration loading, hook lifecycle, remapped input
events, and each key event sent by the remapper.

```powershell
.\dvorakz.exe --debug
```

Use `--debug=trace` to include every key press and release seen by the hook
and every event passed through or sent by DvorakZ in the standard error log.
It also enables `--debug` diagnostics. Log lines may be dropped if the
destination cannot keep up.

```powershell
.\dvorakz.exe --debug=trace
```

## Supported platforms

- Windows
- macOS and Linux (not yet. welcome PR)

## Contribution Guide

AI-generated code is also welcome; however, please manually verify that it works.

**We needs macOS and Linux implementation**. You can use AI.

- https://github.com/zakuro9715/DvorakZ/issues/220
- https://github.com/zakuro9715/DvorakZ/issues/221

## Configuration

```
default: dvorak

src {
  grv 1 2 3 4 5 6 7 8 9 0 - = bspc
  tab q w e r t y u i o p [ ] \
  caps a s d f g h j k l ; ' ret
  lsft z x c v b n m , . / rsft
  lctl lmet lalt spc ralt rmet rctl
}

dvorak {
  def {
    _ _ _ _ _ _ _ _ _ _ _ [ ] _
    _ ' {,} . p y f g c r l / = _
    _ a o e u i d h t n s - _
    _ ; q j k x b m w v z _
    _ _ _ _ _ _ _
  }
}
```


see [./docs/comfig.md](./docs/config.md) and [./docs/dvk-reference.md
](./docs/dvk-reference.md)


## Docs

https://zakuro9715.github.io/DvorakZ/

## Development

- [task](https://taskfile.dev/#/installation):
- [golangci-lint](https://golangci-lint.run/docs/welcome/install/local/):
- lcov (optional, for generate lcov html report)
- [watchexec](https://github.com/watchexec/watchexec) (optional, for pkgsite task)

### Setup

```sh
# Install task and golangci-lint. See Makefile
make
```

On Linux, `task test` requires the GTK 3, Ayatana AppIndicator, and Gio GUI
development packages to compile the tray and GUI simulator packages. On
Ubuntu, install them with:

```sh
sudo apt-get install libgtk-3-dev libayatana-appindicator3-dev libwayland-dev libx11-dev libx11-xcb-dev libxkbcommon-x11-dev libxcursor-dev libxfixes-dev libgles2-mesa-dev libegl1-mesa-dev libvulkan-dev libffi-dev
```

### Tasks

Default task is `test`

- test: Run test
- test.cov: Run test and generate lcov html report
- pkgsite: Run pkgsite server with watch (require `watchexec`)
- update: Update go packages
- lint: Run golangci-lint

See [Taskfile.yaml](Taskfile.yaml)

## Features

- Pause/Resume/Exit from task-tray.

### Configuration

- Easy config file.
- multiple layers supported. Toggle or hold to switch.
- Global configuration. Affects to all layers.
- Source layout as a layer.

## About

### Why DvorakZ?

I'm using DvorakJ for a long time. I like it.

But DvorakJ announced "no longer available" and closed download link.

I' was trying kmonad and kanata. But they are too complex for me.
And There were some problems on my environment. So I decided to create a new one.

### What is DvorakJ?

DvorakJ is a keyboard remapper for Windows, famous in japan.

| DvorakJ is a portable freeware that remaps your keyboard arrangement in Windows Vista, Windows 7, Windows 8 and Windows 10 With DvorakJ, you can use various keyboard arrangements, such as QWERTY, Dvorak and Colemak layouts. Also, you can make use of keyboard layouts of your own creation.

Now, DvorakJ is no longer available. Website was closed.

- [Official Website(Weyback Machine)](https://web.archive.org/web/20230609021050/https://blechmusik.xii.jp/dvorakj/)
- [Source Code on GitHub (Unofficial)](https://github.com/k-ayaki/dvorakj_2023)
- [Download Page (Unofficial)](https://freesoft-100.com/review/dvorakj.html

## Similar Projects

- [Kanata](https://github.com/jtroo/kanata)
- [Kmonad](https://github.com/kmonad/kmonad)
- and others. See [kanata's README](https://github.com/jtroo/kanata#similar-projects)

### Pros/Cons

- DvorakZ is easy to use.
    - Simple configuration file.
    - GUI
- DvorakZ is not complex
    - No support for complex key combinations.
- DvorakZ is a new project.
    - Not stable yet.
- DvorakZ supports Windows for now.
    - Not support Linux or MacOS yet. But planned.

## Acknowledgements

- [DvorakJ](https://web.archive.org/web/20230609021050/https://blechmusik.xii.jp/dvorakj/)
