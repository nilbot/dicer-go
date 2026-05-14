package dicer

// TestEnvironment is the in-process harness equivalent of upstream
// DicerTestEnvironment. The concrete implementation is in
// github.com/nilbot/dicer-go/internal/client/testenv to keep this
// package import-graph minimal.
//
// Typical usage:
//
//	env := testenv.New(t, dicer.TargetConfig{...})
//	defer env.Stop()
//	clerk := env.NewClerk()
//	sl, port := env.NewSlicelet("pod-0")
//	// wait for routing convergence with env.AwaitConverged(ctx)
type TestEnvironment interface {
	NewClerk() (Clerk, error)
	NewSlicelet(podUID string) (Slicelet, int, error)
	Stop() error
}
