# bedrock

The shared core of the Nix-defined OpenTofu tools (quarry, slate, outcrop): one Go CLI core
(plan, apply of a saved plan, state, import guards) and the Nix library `bedrock.lib.mkTool`
that gives a tool its schema evaluation, raw layer, package and fixture tests.

## Use

A tool on bedrock is a flake with a schema, checks and a render function:

```nix
lib = bedrock.lib.mkTool { name = "slate"; schema = ./schema.nix; checks = cfg: [ ]; render = cfg: { ... }; };
packages.slate = bedrock.lib.mkPackage {
  inherit pkgs; name = "slate"; version = "0.1.0";
  plugins = p: [ p.some_provider ];
  env = [ "SOME_PROVIDER_TOKEN" ];   # plan and apply fail early when one is unset
};
```

`mkTool` adds the raw layer to every schema: `<name>.resources.<type>.<name>`,
`<name>.data.<type>.<name>` (plain JSON bodies) and `<name>.imports = [ { to; id; } ]`. A raw
object with the same type and name as a typed one is an error. A tool with Go code passes
`cli = { src; vendorHash; subPackages; }` and calls `tool.Main` from `github.com/0mega24/bedrock/tool`.

Commands: `<name> plan NIX-BUILD-ARGS...` (exit 2: a plan with changes is saved), `<name> apply` (the
saved plan only), `<name> state save|restore FILE|list|show|rm|mv`. The work folder is `$<NAME>_DIR`,
default `${XDG_STATE_HOME:-$HOME/.local/state}/<name>`.

`nix` and `sops` (for `state save` and `state restore`) come from your PATH; the package wraps only
OpenTofu.

Fixture tests: `bedrock-fixtures LIB FIXTURES GOLDEN` (`nix run bedrock#fixtures`); see
`lib/fixtures.sh` and `tests/run.sh`.
