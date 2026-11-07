package main

import (
	"fmt"
	"log"
	"os"

	"github.com/davidho/media-explorer/internal/config"
)

func main() {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		fmt.Fprintln(os.Stderr, "config error:", err)
		os.Exit(1)
	}
	log.Printf("config loaded: %+v", cfg)
}
