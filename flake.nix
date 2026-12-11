{
  description = "bedrock: the shared core of the Nix-defined OpenTofu tools";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-26.11";
  };

  outputs =
    { self, nixpkgs }:
    let
      system = "x86_64-linux";
      pkgs = nixpkgs.legacyPackages.${system};
      src = nixpkgs.lib.fileset.toSource {
        root = ./.;
        fileset = nixpkgs.lib.fileset.unions [
          ./go.mod
          ./go.sum
          ./cmd
          ./tool
        ];
      };
    in
    {
      lib = import ./lib { inherit (nixpkgs) lib; } // {
        mkPackage = import ./lib/package.nix {
          inherit (nixpkgs) lib;
          inherit src;
        };
      };

      packages.${system} = {
        # A tool's tests/run.sh calls this: `bedrock-fixtures LIB FIXTURES GOLDEN` (see the script).
        fixtures = pkgs.writeShellApplication {
          name = "bedrock-fixtures";
          runtimeInputs = [
            pkgs.nix
            pkgs.jq
            pkgs.diffutils
            pkgs.gnugrep
            pkgs.gnused
            pkgs.coreutils
          ];
          # sed indents the output of a failure; ${var//a/b} cannot do that on each line.
          excludeShellChecks = [ "SC2001" ];
          text = builtins.readFile ./lib/fixtures.sh;
        };

        # The generic binary with a test tool's name: what mkPackage gives a tool with no Go code.
        demo = self.lib.mkPackage {
          inherit pkgs;
          name = "demo";
          plugins = _: [ ];
          env = [ "DEMO_TOKEN" ];
          version = "0";
        };
        default = self.packages.${system}.demo;
      };

      devShells.${system}.default = pkgs.mkShellNoCC {
        packages = [
          pkgs.opentofu
          pkgs.nixfmt
          pkgs.statix
          pkgs.deadnix
          pkgs.jq
          pkgs.go
        ];
        # No C compiler here: with cgo on, Go links test binaries against a glibc the shell does
        # not bring, which a machine may not have.
        env.CGO_ENABLED = "0";
      };

      formatter.${system} = pkgs.nixfmt;
    };
}
