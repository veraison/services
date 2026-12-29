## Configuration

`vts-services` is expecting to find the following top-level entries in
configuration:

- `endorsement-store`: endorsements and trust anchor store configuration. See [endorsement store config](/pkg/endorsement/README.md#Configuration).
- `policy`: policy configuration.
  - `store`: policy store configuration. See [kvstore config](/pkg/kvstore/README.md#kv-store-configuration).
  - `agent`: policy agent configuration. See [policy config](/pkg/policy/README.md#Configuration).
- `plugin`: plugin manager configuration. See [plugin config](#plugin-configuration).
- `vts` (optional): Veraison Trusted Services backend configuration. See [trustedservices config](/pkg/vts/README.md#vts-configuration).
- `logging` (optional): Logging configuration. See [logging config](/pkg/log/README.md#Configuration).
- `ear-signer`: Attestation Result signing configuration. See [signer config](/pkg/vts/README.md#ear-signer-configuration).
- `scheme` (optional): Scheme-specific configuration. See below.

#### `plugin` configuration

- `dirs` (optional): a list of directories that contain plugin executables;
  only plugins in the specified directories will be loaded (sub-directories are
  not scanned).

#### `scheme` configuration

`scheme` must be a map of (case insensitive) scheme names to configuration
entries for those schemes. A configuration entry is a map of parameter names to
corresponding parameter values. For example:

```yaml
scheme:
  my_scheme_name:
    foo: 1
    bar: "baz"
```

Parameter values must be either strings, integers or booleans. Bytes values are
also supported as either raw base64-encoded strings, `my_param: "3q2+7w=="`, or
as YAML `!!binary` directives, `my_param: !!binary "3q2+7w=="`.

Valid parameter names, and corresponding expected value types, are
scheme-specific. Please refer to scheme documentation if it exists, otherwise
assume that no parameters are expected (which is the case for most existing
schemes).

Any `scheme` sub-entry that doesn't correspond to a known scheme name will be
ignored.

### Config files

There are two config files in this directory:

- `config.yaml` is designed to be used when running `vts-service` directly form
  this directory. This is no longer supported (use the [native
  deployment](/deployments/native/README.md) instead). It is kept for
  illustrative purposes only.
- `config-docker.yaml` this is the file that is designed to be used when running
  inside the debug docker container. See [debugging docker
  deployment](/deployments/docker/README.md#Debugging). The `debug` command
  inside the debug container will automatically use it. If running the
  executable directly, this file will need to be specified with `--config`
  option.

### Example

```yaml
endorsement-store:
  coserv:
    signer:
      alg: ES256
      key: ./skey.jwk
    max-expiry: 5 mins
  active-plugins:
    - corim-store
  plugin-parameters:
    corim-store:
      dbms: sqlite3
      dsn: store.sql
policy:
  store:
    backend: sql
    sql:
      driver: sqlite3
      datasource: po-store.sql
  agent:
    backend: opa
plugin:
  dirs:
    - ../../plugins/bin/scheme/
    - ../../plugins/bin/store/
vts:
  server-addr: 127.0.0.1:50051
ear-signer:
  alg: ES256
  key: ./skey.jwk
```
