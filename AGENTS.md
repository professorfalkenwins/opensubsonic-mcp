# Standing Instructions for Autonomous Agents

When working on this repository, all AI agents and automated coding assistants must adhere to the following rules:

1. **Simplicity is Critical**: Simplicity is critical. Always try to produce the simplest option that implements the user requirements, taking multiple iterations to simplify as needed. Avoid speculative generalizations, premature abstractions, and unnecessary dependencies.
2. **Test-Driven Development (TDD)**: Follow test-driven development. Cover changes with Go table-driven unit tests and stateful `internal/testfake` integration/E2E tests before or alongside implementation, verified with `go test -race ./...` and `nix flake check`.
3. **Pull Requests & Commits**: Always create a Pull Request for code changes. Create separate commits where the implementation plan has multiple parts, ensuring each commit represents a logical, coherent step.
4. **Clear Version Control History**: Keep diffs minimal and focused (e.g., avoid moving blocks of code to a significantly different location unless explicitly requested) so commit history stays easy to follow.
5. **Elephant-Goldfish Model & Spec Maintenance**: This project follows the [Elephant-Goldfish Model](https://github.com/google/elephant-goldfish-model). Keep the design specification ([docs/designs/opensubsonic-mcp.md](docs/designs/opensubsonic-mcp.md)) up to date whenever changes affect design, behavior, or interfaces.

## Project Conventions

- **Tooling**: Go 1.27 packaged with Nix Flakes. Use `nix develop` for the dev shell, `nix fmt` (or `nix fmt -- --ci`) for formatting, `nix run .#test` for race-detector tests, and `nix flake check` before opening a PR (stage new files with `git add` first so Nix sees them).
- **`stdout` Framing & Pure Go**: Keep production builds pure Go (`CGO_ENABLED=0`) so nothing can bypass `os.Stdout` redirection and corrupt MCP JSON-RPC frames on `stdout`. All logs go to `stderr` via `log/slog`.
- **Secrets**: Never log, echo in errors, or commit credentials (`OPENSUBSONIC_PASSWORD`, `OPENSUBSONIC_API_KEY`, or `*_FILE` contents).
