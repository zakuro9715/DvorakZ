# AGENTS.md

DvorakZ is a keyboard remapper.

## Core Rules

- Keep it simple.
- Keep user-facing text concise. This applies to `README.md` and documents under `docs/` except `docs/internal`.

## Documentation

Features are documented in the `docs/` directory. Follow the relevant documentation when adding a new feature.

- Use the same repository-root path for both the label and destination of links to files and directories, such as `[/docs/testing.md](/docs/testing.md)`.
- Provide the same configuration samples in both TOML and DVK, except for format-specific ones.

### Implementation Documentation

Write documents that explain the implementation in `docs/internal/`.

## Testing

- Read `docs/testing.md` for testing instructions.

## Coding

- Do not prioritize backward compatibility with existing code; breaking changes are acceptable when appropriate.

### Linting

Run `task lint -- <packages>` to lint the Go packages containing changed files.

### Comments

- Do not write unnecessary comments.
- Write brief comments that explain intent in complex code.
- Write documentation comments to exported APIs.
- Write the key name next to hard-coded key codes.

## Checklist

- Review `git diff --check` for whitespace errors in changed files.
- For changed Go files, run `task lint -- <packages>` and `task test PACKAGES='<packages>'` for the packages containing those files. Check that changed Go code has 100% statement coverage.
