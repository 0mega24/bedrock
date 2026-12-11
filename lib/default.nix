# bedrock's library: the parts that every tool on bedrock shares.
{ lib }:
{
  mkTool = import ./mk-tool.nix { inherit lib; };
}
