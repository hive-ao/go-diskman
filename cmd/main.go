// @author Seok Kyun. Choi.
// @since 2026-09-07
package main

import (
	"os"

	"github.com/syakuis/go-diskman/internal/cli"
)

func main() {
	os.Exit(cli.Execute())
}
