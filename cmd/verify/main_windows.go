// Command verify checks a public release without launching the installer.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"photo-rotator/internal/release"
)

func check(dir string) error {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	file := filepath.Join(dir, "SHA256SUMS.txt")
	raw, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	sig, err := os.ReadFile(file + ".sig")
	if err != nil {
		return err
	}
	files, err := release.Inventory(raw, sig)
	if err != nil {
		return err
	}
	for name, hash := range files {
		if err = release.VerifyFile(filepath.Join(dir, name), hash); err != nil {
			return err
		}
		fmt.Println("OK", name)
	}
	return nil
}
func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: verify <release directory>")
		os.Exit(2)
	}
	if err := check(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
