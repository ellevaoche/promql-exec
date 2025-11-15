# Contributing to promql-exec

Thanks for your interest in contributing!

## How to get started

1. **Fork** the repository on GitHub.
2. **Create a branch** for your change:
   ```bash
   git checkout -b my-feature-branch
   ```
3. **Make your changes** (code, tests, docs).
4. **Run go build** to ensure it still compiles:
   ```bash
   go build ./...
   ```
5. **Commit and push** your changes, then open a **Pull Request**.

## Code style

- Keep the code simple and readable.
- Prefer small, focused changes.
- Update the README if you change user-visible behavior.

## Issues and feature requests

- Use GitHub **Issues** to report bugs or propose features.
- When reporting a bug, please include:
  - `go version`
  - `promql-exec` version (if tagged)
  - A short description and, if possible, repro steps.
