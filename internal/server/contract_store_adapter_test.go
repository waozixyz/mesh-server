package server

// Existing Go regression oracles still use this constructor spelling.
func OpenStore(path string) (*Store, error) {
	result := storeOpen(path)
	return result.Value, result.Error
}
