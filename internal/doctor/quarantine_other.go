//go:build !darwin

package doctor

func hasQuarantine(string) (bool, error) { return false, nil }
