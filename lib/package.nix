# mkPackage: the tool's binary with OpenTofu on its PATH. nix and sops are the user's own.
{ lib, src }:
{
  pkgs,
  name,
  # The opentofu.withPlugins selector: p: [ p.some_provider ].
  plugins,
  # Names of the provider variables that must be set to plan and apply.
  env ? [ ],
  # A tool with its own Go program (it calls tool.Main): { src; vendorHash; subPackages; }.
  cli ? null,
  version,
}:
let
  tofu = pkgs.opentofu.withPlugins plugins;
  wrap = "wrapProgram $out/bin/${name} --prefix PATH : ${lib.makeBinPath [ tofu ]}";
in
pkgs.buildGoModule (
  {
    pname = name;
    inherit version;
    nativeBuildInputs = [ pkgs.makeWrapper ];
    meta.mainProgram = name;
  }
  // (
    if cli != null then
      {
        inherit (cli) src vendorHash subPackages;
        postInstall = wrap;
      }
    else
      {
        inherit src;
        vendorHash = "sha256-7K17JaXFsjf163g5PXCb5ng2gYdotnZ2IDKk8KFjNj0=";
        subPackages = [ "cmd/bedrock" ];
        postInstall = ''
          mv $out/bin/bedrock $out/bin/${name}
          ${wrap} --set BEDROCK_TOOL ${name} --set BEDROCK_ENV ${lib.escapeShellArg (lib.concatStringsSep " " env)}
        '';
      }
  )
)
