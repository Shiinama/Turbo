package quic

import (
	"encoding/base64"
	"log"
	"net"
	"time"
)

func (s *nodeSession) handleConnect(msg Message, cc *Connection) {
	conn, err := net.DialTimeout("tcp", msg.Addr, 5*time.Second)
	if err != nil || conn == nil {
		log.Printf("Failed to connect to %s : %v", msg.Addr, err)
		s.closeStream(msg.ID, cc)
		return
	}

	s.mu.Lock()
	if s.connections[msg.ID] != cc {
		s.mu.Unlock()
		conn.Close()
		return
	}
	cc.conn = conn
	s.mu.Unlock()

	data, err := base64.StdEncoding.DecodeString(msg.Data)
	if err == nil && len(data) > 0 {
		_, err = conn.Write(data)
	}
	if err != nil {
		s.closeStream(msg.ID, cc)
		return
	}
	if err := s.transport.send(&Message{Type: "connected", ID: msg.ID}); err != nil {
		s.closeStream(msg.ID, cc)
		return
	}
	go s.relayFromConnToQuic(cc, msg.ID)
	go s.relayFromChanToConn(cc, msg.ID)
}
