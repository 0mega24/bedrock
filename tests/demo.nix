# A small test tool: each item is a terraform_data resource, which OpenTofu has built in (no
# provider download).
{ lib }:
(import ../lib { inherit lib; }).mkTool {
  name = "demo";
  schema =
    { lib, ... }:
    {
      options.demo.items = lib.mkOption {
        type = lib.types.attrsOf (
          lib.types.submodule {
            options.value = lib.mkOption { type = lib.types.str; };
          }
        );
        default = { };
        description = "Each item is one terraform_data resource.";
      };
    };
  checks =
    cfg:
    lib.mapAttrsToList (n: _: "items.${n}: value must not be \"forbidden\"") (
      lib.filterAttrs (_: i: i.value == "forbidden") cfg.items
    );
  render = cfg: {
    resource.terraform_data = lib.mapAttrs (_: i: { input = i.value; }) cfg.items;
  };
}
