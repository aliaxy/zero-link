{
  config,
  lib,
  pkgs,
  ...
}:

{
  # MySQL and Redis stay in Compose. Tests must never boot the application.
  processes = lib.mkIf (!config.devenv.isTesting) {
    rpc = {
      exec = "exec make run-rpc";
      ready = {
        exec = "${lib.getExe pkgs.grpc-health-probe} -addr=127.0.0.1:9090";
        period = 2;
        failure_threshold = 30;
      };
      watch = {
        paths = [
          ../services/link-rpc
          ../services/link-api/pkg/configvalidator
        ];
        extensions = [ "go" ];
      };
    };
    api = {
      exec = "exec make run-api";
      after = [ "devenv:processes:rpc" ];
      ready = {
        http.get = {
          port = 8080;
          path = "/readyz";
        };
        period = 2;
        failure_threshold = 30;
      };
      watch = {
        paths = [
          ../services/link-api
          ../services/link-rpc/client
          ../services/link-rpc/pb
        ];
        extensions = [ "go" ];
      };
    };
    web = {
      ports.http.allocate = 5173;
      exec = "exec pnpm --dir web/admin dev --port ${toString config.processes.web.ports.http.value} --strictPort";
      ready = {
        http.get = {
          host = "localhost";
          port = config.processes.web.ports.http.value;
          path = "/";
        };
        period = 1;
        failure_threshold = 20;
      };
    };
  };
}
