# Veraison Plugin Framework

> **Note**: This section is primarily of interest to core Veraison
> developers. [see here](../../plugins/scheme/README.md) if you wish to learn
> how to implement plugins to support new attestation schemes.

Veraison services functionality can be extended via plugins. Extension points
are defined via interfaces that embed `plugin.IPluggable` interface (which defines
functionality common to all plugins. `plugin.IPluggable` implementations are
loaded via a `plugin.ILoader`, which allows obtaining plugin implementations by
their type.

Veraison plugin handling is implemented on top of HashiCorp [go-plugin
framework](https://github.com/hashicorp/go-plugin).

## Defining new plugin types

All Veraison plugins must implement the `IPluggable` interface:

```go

type IPluggable interface {
	Init(*Parameters) error
	GetName() string
    Fini() error
}

```

A plugin implementation must have a unique name, and it may implement custom
initialization and finalization.

In order to define new extension points (plugin types) for Veraison, one needs
to define a new interface embedding [`plugin.IPluggable`](./interfaces.go), and
provide an RPC channel for that interface.

```go
package myplugin

import (
    "net/rpc"
    "github.com/veraison/services/pkg/plugin"
    "github.com/veraison/services/pkg/plugin/host"
)

const PluginType = "my-plugin"

type IMyPlugin interface {
    plugin.IPluggable

    Method1()
}

var MyPluginRPC = &plugin.RPCChannel[IMyPlugin]{
    GetClient: func(c *rpc.Client) any { return &RPCClient{client: c } },
    GetServer: func(i IMyPlugin) any { return &RPCServer{Impl: i } },
}

type RPCClient struct {
    client *rpc.Client
}

// TODO: implementation of IMyPlugin for RPCClient goes here...
// ---8<----------------------------------------------------------

type RPCServer struct {
    Impl IMyPlugin
}

// TODO: server-side implementation of RPC for PRCServer goes here...
// ---8<----------------------------------------------------------

// RegisterMyPlugin is going to be used by plugins to register their
// implementations of IMyPlugin interface.
func RegisterMyPlugin(i IMyPlugin) {
	err := host.RegisterImplementation(PluginType, i)
	if err != nil {
		panic(err)
	}
}

func init() {
    // plugin type automatically gets registered when someone imports myplugin
	if err := host.RegisterPluginType(PluginType, MyPluginRPC); err != nil {
		panic(err)
	}
}
```

HashiCorp framework supports implementing RPC using `net/rpc` or
[gRPC](https://grpc.io/). [See
here](https://pkg.go.dev/github.com/hashicorp/go-plugin) for further details.

## Creating plugins

> :information_source: For the specifics of how to create implementations of the already
> defined Veraison plugins, see [here](../../plugins/scheme/README.md) for
> `scheme.IHandler`, and [here](../endorsement/README.md) for
> `endorsement.IHandler`.

Plugins are created by implementing the corresponding interface, registering
this implementation under an appropriate type (matching the type that will be
looked for on discovery -- see below), and serving the plugin inside
`main()`:


```go
package main

import (
    "github.com/veraison/services/pkg/plugin"
    "github.com/veraison/services/pkg/plugin/host"

    "myplugin" // see above
)

type Impl struct {}

func (o *Impl) Init(*plugin.Parameters) error { return nil }
func (o *Impl) GetName() string { return "my-implementation" }
func (o *Impl) Fini() error { return nil }
func (o *Impl) Method1() {}

func main() {
    // registers the implementation with type "my-plugin" -- see above
    myplugin.RegisterMyPlugin(&Impl{})
    host.Serve()
}
```

## Discovering and using plugins

In short, you create a loader using `loader.NewPluginLoader`, specify where to
look for plugins, and then look up your plugin via its type.

```go
package main

import (
    "github.com/veraison/services/pkg/config"
    "github.com/veraison/services/pkg/log"
    "github.com/veraison/services/pkg/plugin"
    "github.com/veraison/services/pkg/plugin/loader"

    "myplugin" // see above
)

func main() {

    // Read configuration form a file using github.com/spf13/viper
    v, err := config.ReadRawConfigFromPath("", false)
    if err != nil {
            log.Fatalf("Could not read config sources: %v", err)
    }

    // Extract the sub-secition of config related to plugin management
    subs, err := config.GetSubs(v, "plugin", "*plugin-type")
    if err != nil {
            log.Fatal(err)
    }

    // Extract plugin configuration
    pluginConfig, err := plugin.ParametersMapFromViper(subs["plugin-type"], nil)
    if err != nil {
            log.Fatal(err)
    }

    pluginLoader := loader.NewPluginLoader(log.Named("plugin"))
    defer pluginLoader.Close()

    // load plugins from the configured directories
    for _, dir := range subs["plugin"].GetStringSlice("dirs") {
            if err := pluginLoader.LoadFrom(dir); err != nil {
                    log.Fatal(err)
            }
    }

    for _, loaded := range pluginLoader.Plugins() {
            // plugins must register themselves with type "my-plugin" -- see
            // above.
            pluggable, ok := loaded.Pluggables()[myplugin.PluginType]
            if !ok {
                    continue
            }
            impl := pluggable.(myplugin.IMyPlugin)

            params, ok := pluginConfig[impl.GetName()]
            if !ok {
                    params = plugin.NewParameters()
            }

            if err := impl.Init(params); err != nil {
                    log.Fatal(err)
            }

            // use your plugin
            impl.Method1()
    }
}
```

## Plugin initialization and configuration

Each plugin's `Init()` method is called after the plugin has been discovered and
loaded by the loader. This provides an opportunity for early one-time
initialization of a plugin.

If `Init()` returns an error, this error will be reported and the service will
fail to start. The exception to this is attestation scheme plugins returning
`fault.ErrSkippedPlugin`: these will be unloaded and will not be available for
use later, but other plugins will continue to be loaded.

Plugins can obtain configuration settings by querying `*Parameters` passed to
their `Init()`. `Parameters` are populated from service configuration. Please
see the [VTS service documentation](/cmd/vts-service/README.md) for
specifics.

For example

```go

const defaultTimeout = 10

func (o *Impl) Init(params *plugin.Parameters) error {
    url, err := params.GetString("service_url")
    if err != nil {
        // "service_url" not set or is not a string
        return err
    }
    o.serviceURL = url // will be used by Impl's other methods

    timeout, err := params.DefaultGetInt("timeout", defaultTimeout)
    if err != nil {
        // "timeout" is set but is not an int
        return err
    }
    o.timeout = timeout // will be used by Impl's other methods

    return nil
}
```
