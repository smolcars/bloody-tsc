{
  description = "What it takes to work on bloody-tsc: Blood, Clang, Go and the tools, each in the pinned version";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixpkgs-unstable";

  outputs = { nixpkgs, ... }:
    let
      inherit (nixpkgs) lib;
      # CI installs the same archives, also where there is no Nix: tools/ci/install-blood.sh.
      pins = lib.splitString "\n" (builtins.readFile ./tools/ci/blood.sha256);
      # Go's own library is translated too, so another version of Go gives another tsc/gen.
      go = "1.27.0";
      systems = {
        x86_64-linux = {
          blood = "linux-x86_64";
          go = "linux-amd64";
          goHash = "675c26c449cbb18fc24b74650de1eabbae6e16f64326fd85a283fb3b58280685";
        };
        aarch64-darwin = {
          blood = "macos-arm64";
          go = "darwin-arm64";
          goHash = "90493b3bbd5e10f91d12153198bf1994fd756399b4fec93b49b0c6e2acdeeb3e";
        };
      };
    in
    {
      devShells = lib.mapAttrs
        (system: names:
          let
            pkgs = nixpkgs.legacyPackages.${system};
            llvm = pkgs.llvmPackages_21;
            # Blood prefers a clang-18 or ld.lld-18 of the system to these, unless it is told the path of Clang
            # and finds LLD beside it.
            clang = llvm.clang.override (old: {
              extraBuildCommands = old.extraBuildCommands + "ln -s ${llvm.lld}/bin/ld.lld $out/bin/";
            });

            pin = lib.findFirst (lib.hasInfix "-${names.blood}.") (throw "no Blood for ${system}") pins;
            blood = builtins.match "([0-9a-f]+)  (blood-(.*)-${names.blood}\\.tar\\.gz)" pin;

            # A program as its makers built it. On Linux it gets the loader of Nix, which NixOS needs.
            unpacked = name: version: url: sha256: install: pkgs.stdenvNoCC.mkDerivation {
              pname = name;
              inherit version;
              src = pkgs.fetchurl { inherit url sha256; };
              sourceRoot = ".";
              dontConfigure = true;
              dontBuild = true;
              dontFixup = true;
              installPhase = install;
            };
          in
          {
            default = pkgs.mkShellNoCC {
              packages = [
                (unpacked "blood" (builtins.elemAt blood 2)
                  "https://github.com/anomalyco/blood/releases/download/v${builtins.elemAt blood 2}/${builtins.elemAt blood 1}"
                  (builtins.elemAt blood 0)
                  ''
                    mkdir -p $out/bin
                    cp -R blood blood-dev share std-store $out/bin/
                    ${lib.optionalString pkgs.stdenv.hostPlatform.isLinux ''
                      ${lib.getExe pkgs.patchelf} --set-interpreter ${pkgs.stdenv.cc.bintools.dynamicLinker} $out/bin/blood $out/bin/blood-dev
                    ''}
                  '')
                (unpacked "go" go "https://go.dev/dl/go${go}.${names.go}.tar.gz" names.goHash ''
                  mkdir -p $out/bin
                  cp -R go $out/share-go
                  ln -s ../share-go/bin/go ../share-go/bin/gofmt $out/bin/
                '')
                clang
                llvm.lld
                pkgs.corepack
                pkgs.nodejs
                pkgs.python3
                pkgs.rsync
              ];
              BLOOD_CC = "${clang}/bin/clang";
              LLVM_PROFDATA = "${llvm.llvm}/bin/llvm-profdata";
              hardeningDisable = [ "all" ];
            };
          })
        systems;
    };
}
