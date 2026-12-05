package main

import (
	"fmt"
	"os"

	"danny.vn/trachuan/apps/corpus/internal/sourcechange"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: source-change-check BASE HEAD")
		os.Exit(2)
	}
	if err := sourcechange.Check(".", os.Args[1], os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
