package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/sagernet/bbolt"
)

func TestOpenTellsADamagedDataFile(t *testing.T) {
	check := func(t *testing.T, dir string) {
		t.Helper()
		e, err := Open(Config{DataDir: dir})
		if e != nil {
			e.Close()
		}
		if !errors.Is(err, ErrDataDamaged) {
			t.Fatalf("a damaged file must be told apart: %v", err)
		}
	}
	for _, size := range []int{4096, 16384} {
		t.Run(fmt.Sprintf("%dKiB", size/1024), func(t *testing.T) {
			dir := tempDir(t)
			path := filepath.Join(dir, DataFile)
			db, err := bbolt.Open(path, 0o600, &bbolt.Options{PageSize: size})
			if err != nil {
				t.Fatal(err)
			}
			// bbolt can recover from either metadata page. Overwrite both
			// without truncating the file, including on 16 KiB page systems.
			damage := make([]byte, 2*db.Info().PageSize)
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			file, err := os.OpenFile(path, os.O_WRONLY, 0)
			if err != nil {
				t.Fatal(err)
			}
			_, err = file.Write(damage)
			if err := errors.Join(err, file.Close()); err != nil {
				t.Fatal(err)
			}
			check(t, dir)
		})
	}
	t.Run("truncated", func(t *testing.T) {
		dir := tempDir(t)
		if err := os.WriteFile(filepath.Join(dir, DataFile), []byte("short"), 0o600); err != nil {
			t.Fatal(err)
		}
		check(t, dir)
	})
}
