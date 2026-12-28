package main

import (
	_ "embed"
	"encoding/json"
	"log"

	"picoconnectprotector/frontend"
	"picoconnectprotector/internal/stream"
)

//go:embed build/info.json
var buildInfo []byte

func main() {
	stream.HandlePermissionRequest()
	var metadata struct {
		Info map[string]struct{ ProductVersion string }
	}
	if err := json.Unmarshal(buildInfo, &metadata); err != nil {
		log.Fatal(err)
	}
	frontend.Run("v" + metadata.Info["0804"].ProductVersion)
}
