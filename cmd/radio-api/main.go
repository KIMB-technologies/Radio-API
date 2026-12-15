package main

import (
	"flag"
	"fmt"
	"log"

	"github.com/KIMB-technologies/Radio-API/internal/config"
)

func main() {
	cfgPath := flag.String("config", "radio-api.ini", "path to the INI config file")
	flag.Parse()

	if _, err := config.Load(*cfgPath); err != nil {
		log.Fatal(err)
	}
	fmt.Println("radio-api: repo setup only, no server yet")
}
