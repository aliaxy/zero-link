{ ... }:

{
  tasks = {
    "zero:proto" = {
      description = "Lint the RPC contract without regenerating files";
      exec = "buf lint";
      execIfModified = [
        "buf.yaml"
        "services/link-rpc/proto/link/v1/link.proto"
      ];
    };
    "zero:lint" = {
      description = "Run the repository Go linters";
      exec = "make lint";
    };
    "zero:check" = {
      description = "Check Go, Protobuf, CI scripts, unit tests and known vulnerabilities";
      exec = "make check";
    };
    "zero:test-race" = {
      description = "Run Go unit tests with race detection and coverage";
      exec = "make test-race";
    };
    "zero:test-integration" = {
      description = "Verify unit, store and HTTP suites with local Docker";
      exec = "make test-integration";
    };
    "zero:test-e2e" = {
      description = "Verify the isolated HTTP lifecycle with local Docker";
      exec = "make test-e2e";
    };
    "zero:build-services" = {
      description = "Check both Go builds without frontend dependencies";
      exec = "make build-services";
    };
    "zero:build-spa" = {
      description = "Install locked dependencies and build the admin SPA";
      exec = "make web-install-frozen && make web-build";
    };
    "zero:compose-check" = {
      description = "Validate both Compose files with example values";
      exec = "make compose-check";
    };
    "zero:build" = {
      description = "Compile both Go binaries into bin/ and build the admin SPA";
      exec = ''
        mkdir -p bin
        GOCACHE="$DEVENV_ROOT/.cache/go-build" go build -o bin/ ./services/link-api ./services/link-rpc
        make web-build
      '';
    };
  };
}
