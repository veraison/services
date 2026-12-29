## Notes on Endorsement Store interface

The interface has two classes of methods:

### Get endorsements

1. `GetKeyTriples` and `GetValueTriples`: query for comid key and value
triples using comid environment map as input. These methods also take a label
as input, which is used to identify the attestation scheme. These methods
must return `ErrNotSupported` if the store backend does not support the method.
This could be because of either the store backend not implementing the method
or not supporting the attestation scheme. If the store backend supports the
method and the scheme, but no matches could be found, these methods must return
`ErrNotFound`.

2. `ExecuteCoservQuery`: obtain CoSERV results as output using the base64url
encoded CoSERV query as input. This method also takes a profile as input, which
is used to identify the CoSERV profile. This method must return `ErrNotSupported`
if the store backend does not support the method or if the CoSERV profile is
not supported by the store backend. If the store backend supports the method and
the CoSERV profile, but no match could be found for the requested query, this
method must return `ErrNotFound`. This method should never return a CoSERV
containing empty results (empty AKQ or RVQ).


### Submit endorsements

The method `AddCorimBytes` takes the CoRIM bytes as input along with the
scheme. The implementation must return `ErrNotSupported` if it does not support
the operation or the attestation scheme.

## Configuration
The endorsement store configuration is passed in the `endorsement-store` stanza
of the configuration yaml file.

Example:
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
      dsn: file::memory:?cache=shared
      trace-sql: false
```

* `coserv`: contains the CoSERV configuration parameters of the store: the
`signer` used to sign the results (`key` is the same as for
[`ear-signer`](/pkg/vts/README.md#ear-signer-configuration), `alg` must be one
of `ES256`, `ES384`, or `ES512`), and their `max-expiry`.

* `active-plugins`: contains the list of store plugins that will be used to
construct the endorsement-store. The plugins will be iterated over in the
order they are given in the config.

* `plugin-parameters`: contains parameters for store plugins.

### Notes

* If the `active-plugins` list contains a plugin name which is not loadable,
the service will fail to start.

* If the `active-plugins` section is empty or not present, the service will
fail to start.

* **Important**: For submitting endorsements, only the first store in the list
is used, instead of iterating over the list of active stores. If a read-only
store is used as the first store in the list, the service will fail to start.
