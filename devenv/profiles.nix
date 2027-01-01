{ pkgs, ... }:

{
  # Loading a profile only provides the tools. Generation stays manual.
  profiles.bench.module = {
    packages = [ pkgs.k6 ];
    enterTest = "k6 version";
  };

  profiles.codegen.module = {
    packages = with pkgs; [
      goctl
      protobuf
      protoc-gen-go
      protoc-gen-go-grpc
    ];
    enterTest = ''
      for tool in goctl protoc protoc-gen-go protoc-gen-go-grpc; do
        command -v "$tool"
      done
    '';
  };

  profiles.rpc.module = {
    packages = with pkgs; [
      grpcurl
      grpcui
    ];
    enterTest = ''
      command -v grpcurl
      command -v grpcui
    '';
  };
}
