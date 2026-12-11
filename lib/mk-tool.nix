# mkTool: evaluate a tool's data, check it, turn it into OpenTofu JSON. Every tool gets the raw
# layer: resources, data sources and imports written as plain JSON bodies.
{ lib }:
{
  name,
  # A module with the tool's options under <name>.*.
  schema,
  # cfg: [ "error text" ]
  checks,
  # cfg: { terraform; provider; resource; data; import; locals; ... }
  render,
}:
let
  inherit (lib) mkOption types;

  # type -> name -> body, as OpenTofu's JSON syntax has it.
  blocks = types.attrsOf (types.attrsOf (types.attrsOf types.anything));

  rawModule = {
    options.${name} = {
      resources = mkOption {
        type = blocks;
        default = { };
        description = "Resources written as plain JSON, as resources.<type>.<name> = { ... }.";
      };
      data = mkOption {
        type = blocks;
        default = { };
        description = "Data sources written as plain JSON, as data.<type>.<name> = { ... }.";
      };
      imports = mkOption {
        type = types.listOf (
          types.submodule {
            options = {
              to = mkOption {
                type = types.str;
                description = "The address of the resource that takes the object, such as aws_vpc.main.";
              };
              id = mkOption {
                type = types.str;
                description = "The provider's ID of the object.";
              };
            };
          }
        );
        default = [ ];
        description = "Objects that already exist, to take into the state (import blocks).";
      };
    };
  };

  # A type with no objects is left out: OpenTofu rejects an empty resource block. An object with
  # an empty body stays (terraform_data needs no arguments).
  prune = lib.filterAttrs (_: v: v != { });

  # The raw blocks that the typed options already make: never a silent override.
  clashes =
    kind: typed: raw:
    lib.concatMap (
      type:
      map (
        n: "${name}.${kind}.${type}.${n} is also made by the typed options; use them, or rename the raw one"
      ) (lib.filter (n: typed.${type} ? ${n}) (lib.attrNames raw.${type}))
    ) (lib.filter (type: typed ? ${type}) (lib.attrNames raw));

  evaluate =
    modules:
    let
      cfg =
        (lib.evalModules {
          modules = [
            schema
            rawModule
          ]
          ++ modules;
        }).config.${name};
      typed = render cfg;
      merge =
        typedBlocks: raw:
        lib.recursiveUpdateUntil (
          path: _: _:
          lib.length path >= 2
        ) typedBlocks raw;
      resource = prune (merge (typed.resource or { }) cfg.resources);
      data = prune (merge (typed.data or { }) cfg.data);
      imports = (typed.import or [ ]) ++ cfg.imports;
    in
    {
      errors =
        checks cfg
        ++ clashes "resources" (typed.resource or { }) cfg.resources
        ++ clashes "data" (typed.data or { }) cfg.data;
      tofu =
        removeAttrs typed [
          "resource"
          "data"
          "import"
        ]
        // lib.optionalAttrs (resource != { }) { inherit resource; }
        // lib.optionalAttrs (data != { }) { inherit data; }
        // lib.optionalAttrs (imports != [ ]) { import = imports; };
    };

  # The OpenTofu configuration, or an error that lists every problem in the data.
  plan =
    modules:
    let
      result = evaluate modules;
    in
    if result.errors == [ ] then
      result.tofu
    else
      throw "${name}: the data has errors:\n${lib.concatMapStrings (e: "  - ${e}\n") result.errors}";
in
{
  inherit evaluate plan;

  # The OpenTofu configuration as a file derivation.
  config = { pkgs, modules }: pkgs.writeText "main.tf.json" (builtins.toJSON (plan modules));
}
