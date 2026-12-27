{
  description = "Chess Lab: local chess analysis with several UCI engines, and an opening repertoire trainer";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs =
    { self, nixpkgs }:
    let
      systems = [
        "x86_64-linux"
        "aarch64-linux"
        "x86_64-darwin"
        "aarch64-darwin"
      ];
      forAllSystems = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
    in
    {
      packages = forAllSystems (
        pkgs:
        let
          version = "0.1.0";

          # The frontend (web/dist), built by Vite.
          web = pkgs.buildNpmPackage {
            pname = "chesslab-web";
            inherit version;
            src = ./web;
            npmDepsHash = "sha256-ZKXwa+vTrQ0TeWHH1YNmuFVbwndJAFJnZcMSvEoMcZU=";
            installPhase = ''
              runHook preInstall
              cp -r dist $out
              runHook postInstall
            '';
          };

          # A single binary with the frontend embedded (like `make build`).
          chesslab = pkgs.buildGoModule {
            pname = "chesslab";
            inherit version;
            src = ./.;
            vendorHash = "sha256-yFiIKEYl36Q3bdMmGqr1QXdA5g2YQ02sybrJXmftVHY=";
            subPackages = [ "cmd/chesslab" ];
            tags = [ "embedui" ];
            ldflags = [
              "-s"
              "-w"
            ];
            preBuild = ''
              cp -r ${web} web/dist
              chmod -R u+w web/dist
            '';
            meta = {
              description = "Local chess analysis web app with multi-engine analysis and repertoire training";
              license = pkgs.lib.licenses.gpl3Plus;
              mainProgram = "chesslab";
            };
          };
        in
        {
          inherit chesslab web;
          default = chesslab;
        }
      );

      # `nix flake check`: every Go test (they use testdata/fakeengine, no real engine).
      checks = forAllSystems (pkgs: {
        go-tests = self.packages.${pkgs.stdenv.hostPlatform.system}.chesslab.overrideAttrs {
          pname = "chesslab-tests";
          subPackages = [ ];
        };
      });

      devShells = forAllSystems (pkgs: {
        default = pkgs.mkShell {
          packages = with pkgs; [
            go
            gopls
            nodejs
            gnumake
          ];
        };
      });

      formatter = forAllSystems (pkgs: pkgs.nixfmt);
    };
}
