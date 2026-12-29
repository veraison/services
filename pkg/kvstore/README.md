# KV Store

The key-values (KV) store is Veraison storage layer.  It is used for policies.

It is intentionally "dumb": we assume that the filtering smarts are provided by
the policy store.

The key is a string consisting of the tenant id, scheme, and policy name
delimited by colons -- [see policy store key](/pkg/policy/README.md#policy-store-key).

The value is an array of JSON strings each containing a version of the policy
associated with that key.  The data is opaque to the KV store.  The only
invariant enforced by the KV store is that it is valid JSON.

The `IKVStore` interface defines the required methods for storing, fetching and
deleting KV objects.  Note that (for the moment) there is no method for
patching data in place.  Interface methods for initialising and orderly
terminating the underlying DB are also exposed.

This package contains two implementations of the `IKVStore`:

1. `SQL`, supporting different SQL engines (e.g., SQLite, PostgreSQL, etc. --
   [see below](#alternative-sql-drivers)),
1. `Memory`, a thread-safe in-memory associative array intended for testing.

A `New` method can be used to create either of these from a `Config` object.

## KV Store configuration

`kvstore` expects the following entries in configuration:

- `backend`: the name of the backend to use for the store. Currently supported
  backends: `memory`, `sql`.
- `<backend name>`: an entry with the name of a backend is used to specify the
  configuration for that backend. There may be multiple such entries for different
  backends. Only the entry matching the active backend specified by `backend`
  directive will actually be used. The contents for each entry is specific to
  the backend.

Note: in a config file, `kvstore` configuration will typically be namespaced
under the name of a particular store instance, e.g.

```yaml
policy:
  store:
    backend: sql
    sql:
      driver: sqlite3
```

#### `memory` backend configuration

Currently, `memory` backend does not support any configuration.

#### `sql` backend configuration

> [!NOTE]
> `sqlite3` driver is unsuitable for production or performance testing.

- `driver`: The name of the golang SQL driver. Veraison currently includes the
  following drivers: `sqlite3`, `mysql` (MySQL and MariaDB), and `pgx`
  (Postgres).
- `datasource`: This points to the database the driver will access. The format
  is driver-dependent.
  - `sqlite3`: the path to the sqlite3 database file
  - `pgx`: a URL in the form `postgresql://<user>:<passwd>@<host>:<port>/<database>`
  - `mysql`: string in the form `<user>:<password>@<protocol>(<address>)/<database>`
  (Please see the drivers' documentation for more details.)
- `tablename` (optional): the name of the table within the SQL database that will
  be used by the store. If this is not specified, it will default to `"kvstore"`.
- `max_connections` (optional): the maximum number of parallel connections to
  DBMS that will be opened by the SQL driver. Once this number is reached,
  further transactions will block until a connection becomes available.
  Defaults to `10`.

> [!NOTE]
> `max_connections`, like all settings above, is specific to the
> store for which it is being configured. This means that the total maximum
> number of connections Veraison will try to open is the sum of the
> `max_connections` values for all services that use the store.

## Alternative SQL drivers

To use another SQL driver ([see here](https://go.dev/wiki/SQLDrivers)) in your
code that uses `IKVStore`, the calling code needs to (anonymously) import the
supporting driver.

For example, to use PostgreSQL:
```go
import _ "github.com/lib/pq"
```
Instead, to use SQLite:
```go
import _ "github.com/mattn/go-sqlite3"
```

## SQL schemas

```sql
CREATE TABLE policies (
  kv_key text NOT NULL,
  kv_val text NOT NULL
);
```
