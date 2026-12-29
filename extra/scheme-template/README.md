This directory contains the boilerplate structure for a new attestation scheme
implementation. It is intended as a starting point.

To create a new attestation scheme:

1. Copy the contents of this directory into a new subdirectory under scheme,
   e.g. `cp -r extra/scheme-template plugins/scheme/my-scheme`.
2. Update the `<TODO>` placeholders with relevant information, keeping the
   following conventions in mind:
   - `SchemeName` ought to be in all caps, with underscores separating words,
     e.g. `"MY_SCHEME"`
   - The new subdirectory should be named with the scheme name in all lower
     case with dashes instead of underscores, e.g.

        plugins/scheme/my-scheme

     (note: Go automatically translates dashes to underscores in package names
     when parsing source, so your source  files should specify package as
     `package my_scheme`).
   - The name of the plugin executable will be the same as the subdirectory but
     prefixed with `scheme-` (this is to distinguish from CoSERV backend
     plugins) and use `.plugin` extension, e.g.

        plugins/bin/scheme/scheme-my-scheme.plugin

3. Update `pkg/plugin/loader/builtin_plugins.go` with an entry for your scheme (see
   existing entries there for an example).
