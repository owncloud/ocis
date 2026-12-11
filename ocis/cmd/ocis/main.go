package main

import (
	"fmt"
	"os"

	"github.com/owncloud/ocis/v2/ocis/pkg/command"
	"github.com/owncloud/reva/v2/pkg/diagnostics/pkguse"
)

func main() {
	err := command.Execute()
	pkguse.Dump()
	if err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		os.Exit(1)
	}
}
