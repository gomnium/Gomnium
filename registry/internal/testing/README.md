# Registry test fixtures

These packages exercise registration across actual Go package boundaries:

- [module](module/module.go) owns a small `Provider` interface, a registry, and
  `Register`, `MustRegister`, and `New` functions.
- [provider](provider/provider.go) imports the module and registers constructors
  in `init()`. It represents a separately implemented provider.
- The [consumer test](module/registration_test.go) blank-imports the provider and
  creates it through the module, proving initialization works without an import
  cycle or an explicit registration call in the application.

The helper declarations live in ordinary `.go` files so other test packages can
import them. Go does not expose another package's `_test.go` declarations to
importers. These packages support tests; they are not framework components. The
`internal` boundary keeps them private to Registry's package tree.
