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
      description = "Check Go and Protobuf, then run unit tests";
      after = [
        "zero:proto"
        "zero:lint"
      ];
      exec = "make test";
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
