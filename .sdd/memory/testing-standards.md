# Testing Standards

E2E tests under `test/e2e/` follow a different layout; see `e2e-testing.md` and `test/e2e/README.md`.

## Test Files and Packages

The constitution's Testing section is authoritative: one `<package>_test.go` plus one `<package>_suite_test.go` per package, no legacy `_unit_test.go` / `_intg_test.go` split (still present in many older packages — do not copy it), tests differentiated only by `Label()`.

Always use the external test package (`package virtualmachinesnapshot_test`), as the constitution requires. The `testpackage` linter that would check this is disabled in `.golangci.yml`, so review checks it.

## Test Labels

Use labels from `pkg/constants/testlabels` for test categorization:

```go
Describe("Reconcile",
    Label(
        testlabels.Controller,
        testlabels.API,
    ),
    unitTestsReconcile,
)
```

Add an infrastructure label for each environment a test starts: `testlabels.EnvTest` for envtest and `testlabels.VCSim` for vcsim. A test that starts both, such as one built on `IntegrationTestContextForVCSim`, carries both labels.

## Suite File Pattern

The suite file holds the `TestXxx` entry point and suite-level setup (the suite variable, `BeforeSuite`, `AfterSuite`), never specs. A controller test suite typically looks like this:

```go
var suite = builder.NewTestSuiteForControllerWithContext(
    cource.WithContext(
        pkgcfg.NewContextWithDefaultConfig(),
    ),
    mycontroller.AddToManager,
    manager.InitializeProvidersNoopFn)

func TestMyController(t *testing.T) {
    suite.Register(t, "MyController controller suite", intgTests, unitTests)
}

var _ = BeforeSuite(func() {
    mycontroller.SkipNameValidation = ptr.To(true)
    suite.BeforeSuite()
})

var _ = AfterSuite(suite.AfterSuite)
```

Please note, it is also fine to *not* use this pattern in cases where there should be more control over things at the test-case level.

## Unit Test Pattern

Unit tests use `builder.UnitTestContextForController`:

```go
func unitTests() {
    Describe("Reconcile", Label(testlabels.Controller, testlabels.API), unitTestsReconcile)
}

func unitTestsReconcile() {
    var (
        initObjects []client.Object
        ctx         *builder.UnitTestContextForController
        reconciler  *mycontroller.Reconciler
        fakeProvider *providerfake.VMProvider
    )

    BeforeEach(func() {
        initObjects = nil
        // Set up test objects
    })

    JustBeforeEach(func() {
        ctx = suite.NewUnitTestContextForController(initObjects...)
        fakeProvider = ctx.VMProvider.(*providerfake.VMProvider)
        reconciler = mycontroller.NewReconciler(ctx, ctx.Client, ctx.Logger, ctx.Recorder, ctx.VMProvider)
    })

    AfterEach(func() {
        ctx.AfterEach()
    })

    // Test cases with When/It blocks
    When("resource exists", func() {
        It("should reconcile successfully", func() {
            // ...
        })
    })
}
```

## Integration Test Pattern

Integration tests use `builder.IntegrationTestContextForVCSim`:

```go
func intgTests() {
    Describe("Reconcile", Label(testlabels.Controller, testlabels.API, testlabels.EnvTest, testlabels.VCSim), intgTestsReconcile)
}

func intgTestsReconcile() {
    var (
        ctx      context.Context
        vcSimCtx *builder.IntegrationTestContextForVCSim
    )

    BeforeEach(func() {
        vcSimCtx = suite.NewIntegrationTestContextForVCSim(...)
        ctx = vcSimCtx.Context
    })

    AfterEach(func() {
        vcSimCtx.AfterEach()
    })
}
```

## Test Builders (Dummy Objects)

Use `test/builder` for creating test objects:

```go
vm := builder.DummyBasicVirtualMachine("dummy-vm", namespace)
vmSnapshot := builder.DummyVirtualMachineSnapshot(namespace, "snap-1", vm.Name)
```

## Assertions

Use Ginkgo/Gomega dot imports (`. "github.com/onsi/ginkgo/v2"`, `. "github.com/onsi/gomega"`). Dot imports are allowed only in `_test.go` files and the shared helpers allow-listed in `.golangci.yml` `linters.exclusions.rules` (search for `should not use dot imports`).

### Async Assertions (Eventually / Consistently)

```go
// Wait for condition to become true
Eventually(func(g Gomega) {
    obj := &vmopv1.VirtualMachine{}
    g.Expect(ctx.Client.Get(ctx, objKey, obj)).To(Succeed())
    g.Expect(conditions.IsTrue(obj, vmopv1.SomeCondition)).To(BeTrue())
}).Should(Succeed())

// Verify state remains stable
Consistently(func(g Gomega) {
    // ...
}).Should(Succeed())
```

## Fake Provider Setup

```go
fakeVMProvider.CreateOrUpdateVirtualMachineFn = func(ctx context.Context, vm *vmopv1.VirtualMachine) error {
    return nil  // or return specific error for error path testing
}
```

## Anti-Patterns

1. **Do NOT use `time.Sleep`** - Use `Eventually()` / `Consistently()` instead
2. **Do NOT share mutable state between tests** - Reset in `BeforeEach`
3. **Do NOT skip error checking in setup** - Use `Expect(...).To(Succeed())`
4. **Do NOT test implementation details** - Test observable behavior only
5. **Always clean up** - Use `AfterEach` with `ctx.AfterEach()`
6. **Use descriptive names** - `When("VM does not have VMware Tools", func() { ... })`
