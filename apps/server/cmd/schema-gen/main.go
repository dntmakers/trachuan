package main

import (
	"fmt"
	"os"

	"danny.vn/trachuan/apps/server/cmd/schema-gen/internal/openapiyaml"
	"danny.vn/trachuan/apps/server/internal/mcpapi"
)

func main() {
	err := openapiyaml.Command(os.Args[1:], mcpapi.ChangesOutputSchema())
	if err != nil {
		fmt.Fprintln(os.Stderr, "schema-gen:", err)
		os.Exit(1)
	}
}
