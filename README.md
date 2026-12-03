<h1 align="center">DvorakZ</h1>
<p align="center">
  <a href="https://github.com/zakuro9715/DvorakZ/actions/workflows/test.yaml">
    <img src="https://github.com/zakuro9715/DvorakZ/actions/workflows/test.yaml/badge.svg" alt="test">
  </a>
  <a href="https://codecov.io/gh/zakuro9715/DvorakZ">
    <img src="https://codecov.io/gh/zakuro9715/DvorakZ/graph/badge.svg?token=Q8h30FO6Un" alt="codecov"/>
  </a>
  <a href="https://pkg.go.dev/github.com/zakuro9715/DvorakZ">
    <img src="https://pkg.go.dev/badge/github.com/zakuro9715/DvorakZ.svg" alt="Go Reference">
  </a>
</p>

<p align="center">
  A keyboard remaper, not only dvorak.
</p>

## Usage

```powershell
go build -o dvorakz.exe ./cmd/dvorakz
```

By default, it loads `config.toml`. Pass a different file with `--config`:

```powershell
.\dvorakz.exe --config C:\path\to\config.toml
```

Pass `--debug` to output configuration, hook lifecycle, and remapped scan code
events:

```powershell
.\dvorakz.exe --debug
```

## Development

- [golangci-lint](https://golangci-lint.run/docs/welcome/install/local/)
- lcov (optional)

```
make prepare
```

### pkgsite

```sh
make pkgsite
```

```sh
# require watchexec
make pkgsite.watch
```

## Features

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
