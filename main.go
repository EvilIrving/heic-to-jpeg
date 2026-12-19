package main

import (
	"os"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
)

func main() {
	if shouldRunCLI(os.Args[1:]) {
		os.Exit(runCLI(os.Args[1:], os.Stdout, os.Stderr))
	}

	nsgo.Run(Root,
		nsgo.WindowSize(980, 720),
		nsgo.WindowConstraints(core.WindowConstraints{
			MinWidth:  760,
			MinHeight: 540,
		}),
	)
}
