package store

// SetRandomSlug swaps the slug source for a test and returns the restore.
func SetRandomSlug(f func(prefix string) string) (restore func()) {
	old := randomSlug
	randomSlug = f
	return func() { randomSlug = old }
}
