---
paths:
  - "**/*.go"
---

# Go Practices

## Errors

- Wrap with context as errors propagate, using `%w`: `fmt.Errorf("reading the manifest: %w", err)`.
- Return errors. Only `main` ends the process.
- Say what was wrong and what to do about it.
- `errcheck` runs with `check-blank`, so assigning an error to `_` fails lint.
- `govet`'s `shadow` check is on: name an inner error something other than `err`.

## Context

A function that does I/O or can be canceled takes `context.Context` first. Never store one in a struct.

## Output

Output that was asked for goes to stdout, and everything else to stderr, so a caller can parse stdout.

## Tests

- Describe what the code does for its caller, not how.
- Cover errors and edge cases, not only the path that works.
- A guard that has never been seen failing is not yet a guard. Break what it protects, watch it fail, then restore.

## Documentation

Exported names carry a doc comment that begins with the name. Lint enforces this outside `package main` and tests.
