package quic

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

type Message struct {
	Type string `json:"type"`
	ID   string `json:"id"`
	Addr string `json:"addr,omitempty"`
	Data string `json:"data,omitempty"`
}

type Connection struct {
	conn        net.Conn
	ready       chan struct{}
	pending     [][]byte
	queuedBytes int
}

var (
	activeTransport atomic.Pointer[nodeTransport]
	connected       atomic.Bool
)

const defaultServerURL = "wss://turbo-server-production-1e29.up.railway.app/node"

const (
	quickRetryDelay = 4 * time.Second
	longRetryDelay  = 5 * time.Minute
	nodeReadTimeout = 35 * time.Second
)

func ConnectQuicServer() {
	connectionAttempts := 0
	serverURL := getServerURL()

	for {
		transport, err := dialNodeServer(serverURL)
		if err != nil {
			connected.Store(false)

			retryDelay := retryDelayForAttempt(connectionAttempts)
			log.Printf("Failed to connect to node server at %s. Retrying in %s...", serverURL, retryDelay)
			log.Println(err)
			time.Sleep(retryDelay)
			connectionAttempts++
			continue
		}
		log.Printf("Connected to node server at %s", serverURL)

		activeTransport.Store(transport)
		connectionAttempts = 0

		if err := announceNode(); err != nil {
			log.Printf("Failed to announce node identity: %v", err)
			transport.close()
			time.Sleep(time.Second * 5)
			continue
		}
		connected.Store(true)

		session := nodeSession{transport: transport, connections: make(map[string]*Connection)}
		session.readLoop()

		log.Println("Node connection closed, reconnecting...")
		transport.close()

		time.Sleep(time.Second * 5)
	}
}

func retryDelayForAttempt(connectionAttempts int) time.Duration {
	if connectionAttempts >= 2 {
		return longRetryDelay
	}
	return quickRetryDelay
}

func IsConnected() bool {
	return connected.Load()
}

func (t *nodeTransport) close() {
	activeTransport.CompareAndSwap(t, nil)
	connected.Store(false)
	if t.wsConn != nil {
		t.wsConn.Close()
	} else {
		t.conn.Close()
	}
}

type nodeSession struct {
	transport   *nodeTransport
	mu          sync.Mutex
	connections map[string]*Connection
	queuedBytes int
}

func (s *nodeSession) readLoop() {
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		for id, cc := range s.connections {
			s.removeLocked(id, cc)
		}
	}()
	for {
		var msg Message
		if err := readMessageFromTransport(&msg, s.transport.wsConn, s.transport.conn, nodeReadTimeout); err != nil {
			log.Println("Node read error:", err)
			return
		}
		switch msg.Type {
		case "connect":
			cc := &Connection{ready: make(chan struct{}, 1)}
			s.mu.Lock()
			if old := s.connections[msg.ID]; old != nil {
				s.removeLocked(msg.ID, old)
			}
			s.connections[msg.ID] = cc
			s.mu.Unlock()
			go s.handleConnect(msg, cc)
		case "data":
			data, err := base64.StdEncoding.DecodeString(msg.Data)
			if err != nil {
				continue
			}
			s.enqueue(msg.ID, data)
		case "close":
			s.mu.Lock()
			if cc := s.connections[msg.ID]; cc != nil {
				s.removeLocked(msg.ID, cc)
			}
			s.mu.Unlock()
		case "ping":
			log.Print("received ping")
			if err := s.transport.send(&Message{Type: "pong", ID: msg.ID}); err != nil {
				return
			}
		}
	}
}

// SOCKS sends 4 KiB chunks. Buffer upload bursts without blocking heartbeats,
// and bound retained memory both per stream and across the whole tunnel.
const (
	maxStreamQueueBytes  = 32 << 20
	maxSessionQueueBytes = 96 << 20
	maxStreamQueueFrames = 8192
)

func (s *nodeSession) enqueue(id string, data []byte) {
	if len(data) == 0 {
		return
	}
	s.mu.Lock()
	cc := s.connections[id]
	if cc == nil {
		s.mu.Unlock()
		return
	}
	if cc.queuedBytes+len(data) > maxStreamQueueBytes || s.queuedBytes+len(data) > maxSessionQueueBytes || len(cc.pending) >= maxStreamQueueFrames {
		size := cc.queuedBytes
		s.removeLocked(id, cc)
		s.mu.Unlock()
		log.Printf("Closing stream %s: upload queue limit (%d bytes buffered)", id, size)
		s.transport.send(&Message{Type: "close", ID: id})
		return
	}
	cc.pending = append(cc.pending, data)
	cc.queuedBytes += len(data)
	s.queuedBytes += len(data)
	if len(cc.pending) == 1 {
		select {
		case cc.ready <- struct{}{}:
		default:
		}
	}
	s.mu.Unlock()
}

func (s *nodeSession) dequeue(cc *Connection) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(cc.pending) == 0 {
		return nil
	}
	data := cc.pending[0]
	cc.pending[0] = nil
	cc.pending = cc.pending[1:]
	cc.queuedBytes -= len(data)
	s.queuedBytes -= len(data)
	return data
}

func (s *nodeSession) removeLocked(id string, cc *Connection) {
	delete(s.connections, id)
	s.queuedBytes -= cc.queuedBytes
	cc.queuedBytes = 0
	cc.pending = nil
	close(cc.ready)
	if cc.conn != nil {
		cc.conn.Close()
	}
}

func (s *nodeSession) closeStream(id string, cc *Connection) {
	s.mu.Lock()
	if s.connections[id] != cc {
		s.mu.Unlock()
		return
	}
	s.removeLocked(id, cc)
	s.mu.Unlock()
	s.transport.send(&Message{Type: "close", ID: id})
}

func SendMessage(msg *Message) error {
	t := activeTransport.Load()
	if t == nil {
		return fmt.Errorf("no active node connection")
	}
	return t.send(msg)
}

func (t *nodeTransport) send(msg *Message) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	t.writeMu.Lock()
	defer t.writeMu.Unlock()
	deadline := time.Now().Add(8 * time.Second)
	if t.wsConn != nil {
		if err := t.wsConn.SetWriteDeadline(deadline); err != nil {
			return err
		}
		return t.wsConn.WriteMessage(websocket.TextMessage, append(data, '\n'))
	}
	if err := t.conn.SetWriteDeadline(deadline); err != nil {
		return err
	}
	_, err = t.conn.Write(append(data, '\n'))
	return err
}

func getServerURL() string {
	if url := os.Getenv("TURBO_SERVER_URL"); url != "" {
		return url
	}
	if addr := os.Getenv("TURBO_SERVER_ADDR"); addr != "" {
		return "tcp://" + addr
	}
	return defaultServerURL
}

type nodeTransport struct {
	writeMu sync.Mutex
	conn    net.Conn
	wsConn  *websocket.Conn
}

func dialNodeServer(serverURL string) (*nodeTransport, error) {
	if strings.HasPrefix(serverURL, "ws://") || strings.HasPrefix(serverURL, "wss://") {
		conn, _, err := websocket.DefaultDialer.Dial(serverURL, nil)
		if err != nil {
			return nil, err
		}
		return &nodeTransport{wsConn: conn}, nil
	}

	addr := strings.TrimPrefix(serverURL, "tcp://")
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return nil, err
	}
	return &nodeTransport{conn: conn}, nil
}

func readMessageFromTransport(msg *Message, currentWS *websocket.Conn, currentConn net.Conn, timeout time.Duration) error {
	if currentWS != nil {
		if err := currentWS.SetReadDeadline(time.Now().Add(timeout)); err != nil {
			return fmt.Errorf("set websocket read deadline: %w", err)
		}
		_, data, err := currentWS.ReadMessage()
		if err != nil {
			return err
		}
		return json.Unmarshal(data, msg)
	}

	if currentConn != nil {
		if err := currentConn.SetReadDeadline(time.Now().Add(timeout)); err != nil {
			return fmt.Errorf("set connection read deadline: %w", err)
		}
		return json.NewDecoder(currentConn).Decode(msg)
	}
	return fmt.Errorf("no active node connection")
}
