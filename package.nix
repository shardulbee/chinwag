# Chinwag's Go binary, linked against transcribe.cpp's prebuilt Metal libraries.
{
  lib,
  buildGoModule,
  fetchurl,
  stdenvNoCC,
}:

let
  native = stdenvNoCC.mkDerivation rec {
    pname = "transcribe-native";
    version = "0.2.1";
    src = fetchurl {
      url = "https://github.com/handy-computer/transcribe.cpp/releases/download/v${version}/transcribe-native-${version}-macos-arm64-metal.tar.gz";
      hash = "sha256-KQqVd/n5uhzawXaY+HCrFxxHEPCETZZcvLN6euwThvg=";
    };
    dontFixup = true; # keep the libraries as released and signed
    installPhase = "mkdir -p $out && cp -R . $out/lib";
  };
in
buildGoModule {
  pname = "chinwag";
  version = "0";
  src = lib.fileset.toSource {
    root = ./.;
    fileset = lib.fileset.unions [
      ./go.mod
      ./go.sum
      ./cmd
      ./internal
    ];
  };
  vendorHash = "sha256-R4DhYfEhBNUHEP4zjUDIYY3NTPHSbHAWuQTlfRMIJ/A=";
  subPackages = [ "cmd/chinwag" ];
  env.CGO_ENABLED = 1;
  env.CGO_LDFLAGS = "-L${native}/lib -Wl,-rpath,${native}/lib";
  ldflags = [ "-X main.libDir=${native}/lib" ];
  passthru = { inherit native; };
  meta = {
    description = "Local speech to text on Apple Metal, served on the tailnet";
    mainProgram = "chinwag";
    platforms = [ "aarch64-darwin" ];
  };
}
