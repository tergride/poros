//go:build !windows

package main

import (
	"fmt"
	"os"
)

func showRollbackError(path, detail string) {
	fmt.Fprintf(os.Stderr, "%s\nReport: %s\n", detail, path)
}
