//go:build !windows

package guard

import "log"

func Run([]string) {
	log.Fatal("the Windows traffic guard is unavailable on this system")
}
