package main

import (
	"fmt"
	"os"
)

func main() {
	args := os.Args[1:]
	run := generate
	if len(args) > 0 && args[0] == "image" {
		run, args = generateImage, args[1:]
	}
	if err := run(args); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
