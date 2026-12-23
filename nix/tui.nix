# The console in the terminal, for the fleet's machines: one program, without the web UI, Nix or sops.
{
  lib,
  buildGoModule,
  version ? "dev",
}:

buildGoModule {
  pname = "nixos-manager-tui";
  inherit version;
  src = ../.;
  vendorHash = import ./vendor-hash.nix;

  subPackages = [ "cmd/nixos-manager-tui" ];
  ldflags = [
    "-s"
    "-w"
    "-X main.version=${version}"
  ];

  meta = {
    description = "The nixos-manager console in the terminal";
    homepage = "https://github.com/TheOlympusCloud/nixos-manager";
    mainProgram = "nixos-manager-tui";
    platforms = lib.platforms.linux;
  };
}
