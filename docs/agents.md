# Working with agents

Gomnium keeps its project conventions in [AGENTS.md](https://gitlab.infra.lab.willdoitlater.com/gomnium/gomnium/-/blob/main/AGENTS.md). Each documented module keeps its examples, provider contracts and lifecycle rules beside the Go source. Give your coding agent the files relevant to the change.

## Walk through the cache example

Start with the [cache README](https://gitlab.infra.lab.willdoitlater.com/gomnium/gomnium/-/blob/main/cache/README.md) and the [memory provider](https://gitlab.infra.lab.willdoitlater.com/gomnium/gomnium/-/blob/main/cache/memory/README.md). Try this prompt in your checkout.

> Read AGENTS.md and cache/README.md. Walk me through the memory cache example. Show where it sets a time-to-live, who owns cleanup, and which test verifies the result.

Run the example from [Getting started](getting-started.md) to compare the explanation with the framework's behavior.
