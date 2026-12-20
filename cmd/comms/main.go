package main

import (
	"github.com/HiQ-AI/comms/internal/comms"
	"os"
)

var version = "dev"

func main() { os.Exit(comms.Run(os.Args[1:], os.Stdout, version)) }
