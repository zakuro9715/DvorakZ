# AGENTS.md

DvorakZ is keyboard remaper.

## Rules

- Don't edit README.md without instruction.
- Write doc if necessary.
- Do not prioritize compatibility with existing code; breaking changes are acceptable for any change when appropriate.

## Core Concept

- Keep Simple.

## Docs

Features are documented in `docs/` folder. If you add a new feature, follow the doc.

### Update.

Update following docs if you change the behavior.

- `docs/simulated-keyboard.md`: if you change the simulated keyboard behavior.

## Testing

- Read `docs/testing.md` for testing instructions.

## Code style

### Linting

run `golintci-lint run` to check code style.

### Comments

- Do not write unnecessary comments.
- Add brief comments that explain intent in complex code.
- Add documentation comments to exported APIs.
- Write the key name next to hard-coded key codes.

## Check list

- Run `task lint`
- Run `task test` and check coverage.
