package proxy

import (
	"sync/atomic"
	"testing"
	"time"
)

func TestNodeRecordContinuesFromPersistedTrafficAfterReconnect(t *testing.T) {
	const persistedOutboundBytes = uint64(9_000_000_000)
	const newConnectionBytes = uint64(250_000_000)

	client := &QuicClient{
		ID:         "node-persistent",
		RemoteAddr: "127.0.0.1:8443",
		transport:  "websocket",
		Stats: &ClientStats{
			ConnectTime: time.Now(),
		},
	}

	// ActivateNode supplies this value when a node reconnects.
	atomic.StoreUint64(&client.Stats.OutboundBytes, persistedOutboundBytes)
	atomic.AddUint64(&client.Stats.OutboundBytes, newConnectionBytes)

	record := client.nodeRecord()
	if got, want := record.OutboundBytes, persistedOutboundBytes+newConnectionBytes; got != want {
		t.Fatalf("outbound bytes after reconnect = %d, want lifetime total %d", got, want)
	}
}
