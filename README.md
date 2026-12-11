# bedrock

The shared core of the Nix-defined OpenTofu tools (quarry, slate, outcrop): one Go CLI core
(plan, apply of a saved plan, state, import guards) and the Nix library `bedrock.lib.mkTool`
that gives a tool its schema evaluation, raw layer, package and fixture tests.
