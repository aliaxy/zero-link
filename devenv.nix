{ config, pkgs, ... }:

{
  name = "zero-link";

  # The Go module also supplies gopls, Delve and gotools.
  languages.go.enable = true;

  languages.javascript = {
    enable = true;
    package = pkgs.nodejs_22;
    pnpm.enable = true;
  };

  packages = with pkgs; [
    gnumake
    httpyac
    (go-migrate.overrideAttrs (_: {
      tags = [ "mysql" ];
    }))
  ];

  enterShell = ''
    if [[ -t 2 && ( $- == *i* || -n "''${DIRENV_IN_ENVRC:-}" ) ]]; then
      printf '%s\n' \
        '${config.name}  ·  Go ${config.languages.go.package.version}  ·  Node.js ${config.languages.javascript.package.version}  ·  pnpm ${config.languages.javascript.pnpm.package.version}' \
        '  make infra-up                 Start MySQL and Redis' \
        '  devenv up                     Run RPC, API and Vite' \
        '  devenv tasks run zero:check   Lint and run unit tests' >&2
    fi
  '';
}
