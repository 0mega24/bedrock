# bedrock

The shared core of the Nix-defined OpenTofu tools (quarry, slate, outcrop): one Go CLI core
(plan, apply of a saved plan, state, import guards) and the Nix library `bedrock.lib.mkTool`
that gives a tool its schema evaluation, raw layer, package and fixture tests.
Status: new. Design: 0mega24/nixos docs/plans/provider-tools.md (local plan, not in this repo).

## Build and test

| Job | Command |
|---|---|
| All targets | `make help` |
| Merge check | `make check` |
| Format / check | `make fmt` / `make fmt-check` (nixfmt, gofmt) |
| Lint | `make lint` (statix, deadnix, go vet) |
| Test | `make test` (Go tests, fixture tests, golden files, tofu validate) |

Dev environment: `nix develop` (the Makefile enters it by itself).
`flake.lock` changes only through `nix flake lock` or `nix flake update <input>`.

## Folder map

Folders appear with their first code; README.md has the layout.

## Rules for this repo

- Public repo: no lab facts in commits (no real IPs, host names, MACs, tokens, emails). Fixtures
  use documentation addresses (192.0.2.0/24, 198.51.100.0/24, 2001:db8::/32, example.com).
  Before each push: `nix run nixpkgs#gitleaks -- git --redact .` is clean.
- Apply takes a saved plan only, shown first. Adoption by `import` blocks plans zero changes.
- State is encrypted outside this repo; tokens come from the environment only, never from disk.
- Tests use fixtures only; no test touches a real service.
- A check only catches what the API would refuse. A check that only restricts is not allowed.
- A decision record is necessary before: a new flake input, a schema change, a new provider.

## Orchestration (project part)

Worktree: `tdm new <id> bedrock` (with nixos for schema changes). Merge check: `make check`.

## Session start and end

Default.
