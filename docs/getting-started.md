# Getting started

Run a cache example from the framework checkout. The memory provider keeps everything in-process, so this first run needs only Git and Go 1.27 or newer.

```sh
git clone https://gitlab.infra.lab.willdoitlater.com/gomnium/gomnium.git
cd gomnium
go test ./cache -run '^ExampleNew$' -v
```

The example imports the memory provider to register its factory, creates a cache, sets a value with a time-to-live and reads it back. The code that creates the cache owns its cleanup. [Read the example](https://gitlab.infra.lab.willdoitlater.com/gomnium/gomnium/-/blob/main/cache/example_test.go).

## Choose your next step

Use the [module reference](modules.md) to choose a module for your application. Start with Server if you need a shared HTTP lifecycle, or Registry if you want to see how Gomnium constructs named providers.

For a project using AI coding tools, see [Working with agents](agents.md).
