# AGENTS.md

DvorakZ is a keyboard remapper.

## Core Rules

- Keep it simple.
- Keep user-facing text concise. This applies to `README.md` and documents under `docs/` except `docs/internal`.

## Documentation

Features are documented in the `docs/` directory. Follow the relevant documentation when adding a new feature.

- Use the same repository-root path for both the label and destination of links to files and directories, such as `[/docs/testing.md](/docs/testing.md)`.

### Implementation Documentation

Write documents that explain the implementation in `docs/internal/`.

## Testing

- Read `docs/testing.md` for testing instructions.

## Coding

- Do not prioritize backward compatibility with existing code; breaking changes are acceptable when appropriate.

### Linting

Run `golangci-lint run files` to check code style.

### Comments

- Do not write unnecessary comments.
- Write brief comments that explain intent in complex code.
- Write documentation comments to exported APIs.
- Write the key name next to hard-coded key codes.

## Checklist

- Run `task lint`.
- Run `task test` and check coverage target (100% for changed code)
