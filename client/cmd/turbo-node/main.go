package main

import (
	"log"

	"client/quic"
)

func main() {
	nodeID, err := quic.NodeID()
	if err != nil {
		log.Fatalf("load node identity: %v", err)
	}

	log.Printf("Starting headless Turbo node %s", nodeID)
	quic.ConnectQuicServer()
}
