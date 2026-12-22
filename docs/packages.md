# Packages

## Summary

- public packages can be used by other repositories.
    - After first release, public packages keep API in same version.
    - Now is still experimental, so API can be changed.
- packages under /internal is non-public package.
    - Not recommended to use internal packages in other repositories.
- cmd is a special package, which is used to build executable binaries.

## Go Package API

- Define each Go package's exported functions in `api.go`.
- Have each function in `api.go` delegate to an unexported function that contains the implementation.
- Test the package's exported functions in `api_test.go` using an external test package named `<package>_test`.
- See [/docs/testing.md](/docs/testing.md) for testing guidance.

## Packages List

See [godoc](https://pkg.go.dev/github.com/zakuro9715/DvorakZ) or local pkgsite with `task pkgsite`
