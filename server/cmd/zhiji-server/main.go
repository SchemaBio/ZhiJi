package main

import (
	"fmt"
	"os"

	octapp "github.com/SchemaBio/Octopus/pkg/app"
	"github.com/SchemaBio/ZhiJi/server/internal/config"
	"github.com/SchemaBio/ZhiJi/server/internal/somatic"
)

func main() {
	config.ApplyProcessDefaults()
	plugin := somatic.NewPlugin()
	if err := octapp.New(plugin).Run(os.Args); err != nil {
		fmt.Fprintf(os.Stderr, "FATAL: %v\n", err)
		os.Exit(1)
	}
}
