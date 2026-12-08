## Go Style

Target Go 1.26+. Run `task build`, `task test` (`go test -race`), and `task lint`.

**Doc comments on exported identifiers only.** Exported types, funcs, and the package itself carry a doc comment that starts with the identifier name (`// NewRootCmd builds …`). Unexported helpers get none. No other comments except TODOs, non-obvious workarounds, or disabled code.

**Errors wrap with `%w`.** Return failures up the stack with `fmt.Errorf("…: %w", err)` and inspect them with `errors.Is` / `errors.As`, never string matching. See STYLEGUIDE.md § Errors.

**Structured logging via `log/slog`.** Diagnostics go through the configured default logger (`slog.Info`, `slog.Debug`) with key-value attrs — never `fmt.Println` for logging. See `internal/log`.

**Linting.** Don't contort code to satisfy a linter — no widening to `any`, needless type assertions, or `//nolint` scar tissue. Pre-commit hooks (`prek`: `gofumpt`, `goimports`, `golangci-lint`) handle mechanical formatting on commit (`uvx prek install` once to activate).

**Writing docs.** For docs, READMEs, or reference pages, use the `writing-docs` skill and run `slop-cop check <file> --lang=markdown` (or `/slop-cop-check` if `slop-cop` isn't on PATH).

@STYLEGUIDE.md
