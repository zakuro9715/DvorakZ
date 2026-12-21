---
name: review
description: >-
  Use when asked to simplify the design of DvorakZ code or identify unnecessary
  complexity. Review the requested scope and propose concrete simplifications,
  including justified breaking changes.
---

# Review

Weigh simplification against breaking changes to public APIs, TOML, or the CLI.
Keep edits within the authorized scope.

## Steps

1. Determine scope. Use the requested files, packages, feature, repository,
   or diff. Use the requested comparison base when specified. Otherwise use
   the PR's target branch for a PR review or default to `main` for a local
   branch review. Compare the selected base and head with
   `git diff <base>...<head>`. For a review of all work in progress, use
   `git diff HEAD` for the net tracked changes and inspect relevant untracked
   files (`git ls-files --others --exclude-standard`). For a staged-only review,
   use `git diff --cached`. For an unstaged-only review, use `git diff` and
   inspect relevant untracked files. Ask only if the request and Git state
   leave the target ambiguous.
2. Read context. Inspect callers, related tests (`*_test.go`,
   [/tests](/tests), [/config/tests](/config/tests)), and docs
   ([/docs/config.md](/docs/config.md), [/docs/internal](/docs/internal)).
3. Look for simplifications.
   - Remove or flatten unnecessary abstractions, indirection, redundant
     or mutable state, needless concurrency/locking, and scattered boundaries.
   - Consider the simplest design for today's requirements. Propose breaking
     changes when they offer a simpler design worth the impact.
   - Use heavy mocks, tangled test setups, and documentation drift or caveats
     as clues.

## Rules

- Skip individual findings covered by [/.golangci.yml](/.golangci.yml).
  Report underlying design problems that cause recurring lint findings.
- Preserve clarity, correctness, OS-specific handling, and coverage ([/docs/testing.md](/docs/testing.md)).
- Say when there are no findings.

## Output

Group findings into non-breaking and breaking changes, ordered by
impact (omit empty groups). For each finding, concisely cover:

- Location & why it is complex
- Simplification (concrete Before → After structure or sketch)
- What disappears (types, layers, state, branches, or doc caveats)
- Required behavior and verification (what must still work, the relevant
  caller, spec, or test that establishes it, and how to verify it)
- Breaking impact and migration (for breaking proposals: affected API,
  TOML or CLI behavior, tests and docs, and migration steps)

Use `refactor` to implement proposals the user selects or authorizes through
stated criteria.
