package dbutil

// IgnoreCleanupError runs a deferred cleanup, such as closing rows or rolling
// back a finished transaction, whose error cannot change the result.
func IgnoreCleanupError(cleanup func() error) {
	_ = cleanup()
}
