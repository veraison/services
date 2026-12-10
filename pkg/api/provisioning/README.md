## Configuration

`provisioning-services` is expecting to find the following top-level entries in
configuration:

- `provisioning`: provisioning service configuration. See [below](#provisioning-service-configuration).
- `vts`: Veraison Trusted Services backend configuration. See [trustedservices config](/vts/trustedservices/README.md#Configuration).

### `provisioning` configuration

- `listen-addr` (optional): the address, in the form `<host>:<port>` the provisioning
  server will be listening on. If not specified, this defaults to
  `localhost:8443`.
- `protocol` (optional): the protocol that will be used. Must be either "http" or "https". Defaults to "https" if not specified.
- `cert`: path to the x509 certificate to be used. Must be specified if protocol is "https"
- `cert-key`: path to the key associated with the certificate specified in `cert`. Must be specified if protocol is "https"
- `max-payload-size` (optional): the maximum permitted size of request payload
  (i.e. the submitted endorsements). This must be an integer value with an
  optional unit specifier (e.g. "KB"); the default is "1MB".
- `activate-on-submit` (optional): the activation policy at submission time. Must be a boolean.
  If `false`, endorsements are kept in a deactivated state after submission. If `true`, endorsements
  are activated upon submission. Default is `true`.

### Example

```yaml
provisioning:
  listen-addr: localhost:8888
  protocol: https
  cert: provisioning.crt
  cert-key: provisioning.key
  max-payload-size: 4MB
  activate-on-submit: true
vts:
  server-addr: 127.0.0.1:50051
```
