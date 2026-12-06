{
  description = "Chinwag: Parakeet and Cohere speech to text on Apple Metal, served on the tailnet";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixpkgs-unstable";

  outputs =
    { nixpkgs, ... }:
    {
      packages.aarch64-darwin.default = nixpkgs.legacyPackages.aarch64-darwin.callPackage ./package.nix { };
    };
}
