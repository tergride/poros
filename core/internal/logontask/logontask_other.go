//go:build !windows

package logontask

func Remove(core, dataDir string) error {
	return clearRemoval(dataDir)
}

func Exists(core string) (bool, error) {
	return false, nil
}
