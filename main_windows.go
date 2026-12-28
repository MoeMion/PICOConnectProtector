package main

import (
	"picoconnectprotector/frontend"
	"picoconnectprotector/internal/stream"
)

func main() {
	stream.HandlePermissionRequest()
	frontend.Run()
}
