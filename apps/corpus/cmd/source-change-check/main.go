package main

import (
	"fmt"
	"os"

	"danny.vn/trachuan/apps/corpus/internal/sourcechange"
)

func main() {
	if len(os.Args) != 3 {
		if _, err := fmt.Fprintln(os.Stderr, "usage: source-change-check BASE HEAD"); err != nil {
			os.Exit(1)
		}
		os.Exit(2)
	}
	if err := sourcechange.Check(".", os.Args[1], os.Args[2]); err != nil {
		if _, writeErr := fmt.Fprintln(os.Stderr, err); writeErr != nil {
			os.Exit(1)
		}
		os.Exit(1)
	}
}
