# bedrock

The shared core of Nix-defined OpenTofu tools. A tool on bedrock is a Nix schema for a provider's
objects, checks, and a render function; bedrock gives it the rest: evaluation, a raw layer for
every provider resource, an OpenTofu-wrapped package, the CLI (plan, apply of a saved plan,
encrypted state), and a fixture test harness.

Tools on bedrock: [quarry](https://github.com/0mega24/quarry) (Proxmox VE),
[slate](https://github.com/0mega24/slate) (Cloudflare),
[outcrop](https://github.com/0mega24/outcrop) (DigitalOcean).

## Install

```nix
inputs.bedrock.url = "github:0mega24/bedrock";
```

Go code of a tool imports `github.com/0mega24/bedrock/tool`.

## Example: a tool

```nix
# flake.nix of a tool
lib = bedrock.lib.mkTool {
  name = "slate";
  schema = ./lib/schema.nix;          # options under slate.*
  checks = cfg: [ ];                  # error strings: only what the API would refuse
  render = cfg: { resource = { }; };  # OpenTofu JSON
};
packages.${system}.slate = bedrock.lib.mkPackage {
  inherit pkgs;
  name = "slate";
  version = "0.1.0";
  plugins = p: [ p.cloudflare_cloudflare ];
  env = [ "CLOUDFLARE_API_TOKEN" ];   # plan and apply fail early when one is unset
  # cli = { src; vendorHash; subPackages; };  # only for a tool with its own Go commands
};
```

A tool without Go code uses bedrock's generic binary. A tool with Go code calls `tool.Main` with
its extra commands and hooks (quarry uses the hooks for its guards and adoption).

## Commands

Every tool has the same core commands:

| Command | What it does |
|---|---|
| `<tool> plan NIX-BUILD-ARGS...` | Builds the configuration, plans, saves the plan and its hash (exit 2: changes) |
| `<tool> apply` | Applies the saved plan only; refuses when the configuration changed |
| `<tool> state save FILE` / `restore FILE` | The state, encrypted with sops |
| `<tool> state list\|show\|rm\|mv` | OpenTofu state commands in the work folder |

The work folder is `$<TOOL>_DIR`, default `${XDG_STATE_HOME:-$HOME/.local/state}/<tool>`. An
`import` block that would also change or replace what it imports is refused.

## Raw layer

`mkTool` adds to every schema:

```nix
<tool>.resources.<type>.<name> = { ... };  # any resource of the provider, as OpenTofu JSON
<tool>.data.<type>.<name> = { ... };       # any data source
<tool>.imports = [ { to = "<type>.<name>"; id = "<id>"; } ];
```

A raw object with the same type and name as a typed one is an error.

## Requirements

`nix` on your PATH; `sops` for `state save` and `state restore`. The package wraps OpenTofu with
the tool's providers.

## Develop

| Command | What it does |
|---|---|
| `make check` | The merge gate: format, lint, tests, build |
| `make test` | Go tests, fixtures, golden files, `tofu validate` |
| `make fmt` / `make check format` | Format / check the format |

Fixture tests for a tool: `nix run github:0mega24/bedrock#fixtures -- LIB FIXTURES GOLDEN`.

## License

Apache-2.0. Copyright 2026 Sean Lidy (0mega24/omega24). See [LICENSE](LICENSE).
