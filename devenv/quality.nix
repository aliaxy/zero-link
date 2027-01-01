{ pkgs, ... }:

{
  # .golangci.yml already enables revive and gofumpt.
  packages = with pkgs; [
    golangci-lint
    golangci-lint-langserver
    buf
    govulncheck
    actionlint
    shellcheck
  ];

  enterTest = ''
    for tool in go gopls dlv golangci-lint golangci-lint-langserver httpyac node pnpm govulncheck; do
      command -v "$tool"
    done
    migrate -help 2>&1 | grep -qw mysql
    buf lint
    make test
  '';
}
