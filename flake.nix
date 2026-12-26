{
  description = "OpenSubsonic MCP server (stdio)";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-26.11";
  };

  outputs =
    { self, nixpkgs }:
    let
      systems = [
        "x86_64-linux"
        "aarch64-linux"
        "x86_64-darwin"
        "aarch64-darwin"
      ];
      forAllSystems = nixpkgs.lib.genAttrs systems;
      version = "1.0.0";
      commit = self.shortRev or self.dirtyShortRev or "unknown";
    in
    {
      packages = forAllSystems (
        system:
        let
          pkgs = nixpkgs.legacyPackages.${system};
        in
        {
          default = pkgs.buildGo127Module {
            pname = "opensubsonic-mcp";
            inherit version;
            src = ./.;
            subPackages = [ "cmd/opensubsonic-mcp" ];
            vendorHash = "sha256-c/GwMk0biLP+wvLZIEvJvolhJ0DN33mAySPwAd5p73I=";
            env.CGO_ENABLED = 0;
            ldflags = [
              "-s"
              "-w"
              "-X main.version=${version}"
              "-X main.commit=${commit}"
            ];
          };
        }
      );

      apps = forAllSystems (
        system:
        let
          pkgs = nixpkgs.legacyPackages.${system};
          testApp = pkgs.writeShellApplication {
            name = "opensubsonic-mcp-test";
            runtimeInputs = [
              pkgs.go_1_27
              pkgs.stdenv.cc
            ];
            text = ''
              export CGO_ENABLED=1
              if [[ $# -eq 0 ]]; then
                exec go test -race ./...
              fi
              exec go test -race "$@"
            '';
          };
        in
        {
          default = {
            type = "app";
            program = "${self.packages.${system}.default}/bin/opensubsonic-mcp";
            meta.description = "Run the OpenSubsonic MCP server (stdio)";
          };
          test = {
            type = "app";
            program = "${testApp}/bin/opensubsonic-mcp-test";
            meta.description = "Run the Go test suite with the race detector";
          };
        }
      );

      formatter = forAllSystems (
        system:
        let
          pkgs = nixpkgs.legacyPackages.${system};
        in
        pkgs.treefmt.withConfig {
          name = "opensubsonic-mcp-treefmt";
          runtimeInputs = [
            pkgs.go_1_27
            pkgs.nixfmt
          ];
          settings = {
            on-unmatched = "info";
            formatter = {
              nixfmt = {
                command = "nixfmt";
                includes = [ "*.nix" ];
              };
              gofmt = {
                command = "gofmt";
                options = [ "-w" ];
                includes = [ "*.go" ];
              };
            };
          };
        }
      );

      devShells = forAllSystems (
        system:
        let
          pkgs = nixpkgs.legacyPackages.${system};
        in
        {
          default = pkgs.mkShell {
            packages = [
              pkgs.go_1_27
              pkgs.golangci-lint
              pkgs.gopls
              pkgs.goreleaser
              pkgs.nixfmt
            ];
          };
        }
      );

      checks = forAllSystems (
        system:
        let
          pkgs = nixpkgs.legacyPackages.${system};
          pkg = self.packages.${system}.default;
        in
        {
          default = pkgs.stdenv.mkDerivation {
            name = "opensubsonic-mcp-checks";
            src = ./.;
            nativeBuildInputs = [
              pkgs.git
              pkgs.go_1_27
              pkgs.goreleaser
              pkgs.nixfmt
            ];
            env = {
              CGO_ENABLED = "1";
            };
            buildPhase = ''
              export HOME="$TMPDIR"
              export GOCACHE="$TMPDIR/go-cache"
              export GOPATH="$TMPDIR/go"
              ${pkgs.lib.optionalString (pkg ? goModules && pkg.goModules != null) ''
                ln -s ${pkg.goModules} vendor
                export GOFLAGS="-mod=vendor"
              ''}
              nixfmt --check flake.nix
              test -z "$(gofmt -l .)"
              (
                tmp="$(mktemp -d)"
                cp .goreleaser.yaml "$tmp/"
                cd "$tmp"
                git init -q
                git remote add origin https://github.com/tomgray/opensubsonic-mcp.git
                goreleaser check
              )
              go vet ./...
              go test -race ./...
            '';
            installPhase = ''
              touch "$out"
            '';
          };
        }
      );
    };
}
