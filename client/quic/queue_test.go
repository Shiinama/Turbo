package quic

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"testing"
	"time"
)

func TestFullStreamQueuePreservesHeartbeatAndOtherStream(t *testing.T) {
	node, server := net.Pipe()
	defer server.Close()
	server.SetDeadline(time.Now().Add(3 * time.Second))
	slow, slowPeer := net.Pipe()
	defer slowPeer.Close()
	fast, fastPeer := net.Pipe()
	defer fastPeer.Close()
	fastPeer.SetDeadline(time.Now().Add(3 * time.Second))
	a := &Connection{conn: slow, ready: make(chan struct{}, 1)}
	b := &Connection{conn: fast, ready: make(chan struct{}, 1)}
	session := &nodeSession{transport: &nodeTransport{conn: node}, connections: map[string]*Connection{"a": a, "b": b}}
	done := make(chan struct{})
	go func() { session.readLoop(); close(done) }()
	defer func() { server.Close(); <-done; node.Close() }()
	go session.relayFromChanToConn(b, "b")

	enc, dec := json.NewEncoder(server), json.NewDecoder(server)
	send := func(id, kind, payload string) {
		t.Helper()
		if err := enc.Encode(Message{ID: id, Type: kind, Data: base64.StdEncoding.EncodeToString([]byte(payload))}); err != nil {
			t.Fatal(err)
		}
	}
	expect := func(id, kind string) {
		t.Helper()
		var msg Message
		if err := dec.Decode(&msg); err != nil {
			t.Fatal(err)
		}
		if msg.ID != id || msg.Type != kind {
			t.Fatalf("got %+v, want %s %s", msg, id, kind)
		}
	}
	// Fill A with normal-sized frames, while its peer is stalled.
	chunk := make([]byte, 4096)
	for i := 0; i < maxStreamQueueFrames; i++ {
		session.enqueue("a", chunk)
	}
	if a.queuedBytes != maxStreamQueueBytes {
		t.Fatalf("burst retained %d bytes", a.queuedBytes)
	}
	send("a", "data", "overflow")
	expect("a", "close")
	if _, err := slowPeer.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("slow stream still open: %v", err)
	}
	send("b", "data", "one")
	send("heartbeat", "ping", "")
	expect("heartbeat", "pong")
	send("b", "data", "two")
	buf := make([]byte, 6)
	if _, err := io.ReadFull(fastPeer, buf); err != nil || string(buf) != "onetwo" {
		t.Fatalf("healthy stream: %q, %v", buf, err)
	}
}

func TestUploadBurstDrainsInOrderAndReleasesBudget(t *testing.T) {
	local, peer := net.Pipe()
	defer local.Close()
	defer peer.Close()
	peer.SetDeadline(time.Now().Add(3 * time.Second))
	cc := &Connection{conn: local, ready: make(chan struct{}, 1)}
	s := &nodeSession{connections: map[string]*Connection{"upload": cc}}
	const frames = 1024
	for i := 0; i < frames; i++ {
		data := make([]byte, 4096)
		binary.BigEndian.PutUint32(data, uint32(i))
		s.enqueue("upload", data)
	}
	go s.relayFromChanToConn(cc, "upload")
	buf := make([]byte, 4096)
	for i := 0; i < frames; i++ {
		if _, err := io.ReadFull(peer, buf); err != nil {
			t.Fatal(err)
		}
		if seq := binary.BigEndian.Uint32(buf); seq != uint32(i) {
			t.Fatalf("frame %d arrived at %d", seq, i)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if cc.queuedBytes != 0 || s.queuedBytes != 0 {
		t.Fatal("queue budget not released")
	}
	s.removeLocked("upload", cc)
}
