---
name: refactor
description: >-
  Implement simplifications in a requested area of DvorakZ or carry out
  proposals the user authorizes after or as part of a design review. Apply
  justified breaking changes within the agreed scope.
---

# Refactor

Simplify code within the agreed scope. Remove compatibility shims for authorized breaking changes.

## Steps

1. Align on the target.
   - If implementing proposals from the `review` skill, apply the proposals
     the user selected or that meet their criteria.
   - Otherwise, read the target, callers, tests, and docs, and identify what
     can be deleted or flattened (using the same lenses as `review`).
   - Treat breaking changes to public APIs, TOML, or the CLI that the user
     explicitly requested or accepted as approved. Confirm additional breaking
     impact before implementing it. Clarify scope if it remains unclear after
     inspecting the target and its callers.
2. Establish a safety net. Run `task test` before editing. For non-breaking
   refactors, add missing unit or behavior tests ([/tests](/tests),
   [/config/tests](/config/tests)) first if the affected behavior is uncovered.
3. Simplify.
   - Remove unnecessary abstractions, indirection, redundant state, and
     compatibility shims.
   - When making a breaking change, update all callers, tests,
     [/examples](/examples), and docs ([/docs/config.md](/docs/config.md),
     [/docs/internal](/docs/internal)) in full—do not leave transitional
     aliases or legacy branches.
   - Simplify affected tests and docs alongside production code so mocks,
     scaffolding, and doc caveats disappear with the complexity.
   - Make small, verifiable changes.
4. Verify.
   - Run `task lint` and `task test`.
   - Generate the coverage report with `task test` as described in
     [/docs/testing.md](/docs/testing.md). Compare the report with the diff to
     check the 100% coverage target for added or modified Go statements.
   - Run `task bench` when touching hot paths (e.g. `keyboard`) if performance
     could regress.

## Rules

- Preserve clarity, correctness, and OS-specific handling (`internal/linux`, `internal/windows`).
- Do not mix unrelated feature additions into a refactor.
- Do not commit unless the user asks.

## Output

Report changes and removals, any breaking changes and migration steps,
and verification results.
