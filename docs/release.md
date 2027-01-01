# Release

Pushing a `v*` tag builds the Windows binaries with [GoReleaser](https://goreleaser.com/)
and publishes them to GitHub Releases.

```sh
git tag v0.1.0
git push origin v0.1.0
```

Tags with a suffix such as `v0.1.0-rc.1` are published as pre-releases.

## Local build

Install [GoReleaser](https://goreleaser.com/install/), then build the archives
into `dist/` without publishing:

```sh
task release.snapshot
```

See [/.goreleaser.yaml](/.goreleaser.yaml) for the configuration.
