//go:build !windows

package multigate

func protectClusterSecretDir(string) error {
	return nil
}

func protectClusterSecretFile(string) error {
	return nil
}
