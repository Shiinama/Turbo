package quic

import (
	"encoding/base64"
	"sync/atomic"
)

var (
	uploadedBytes   atomic.Uint64
	downloadedBytes atomic.Uint64
)

type TrafficStats struct {
	UploadedBytes   uint64
	DownloadedBytes uint64
	TotalBytes      uint64
}

func TrafficSnapshot() TrafficStats {
	uploaded := uploadedBytes.Load()
	downloaded := downloadedBytes.Load()
	return TrafficStats{
		UploadedBytes:   uploaded,
		DownloadedBytes: downloaded,
		TotalBytes:      uploaded + downloaded,
	}
}

func (s *nodeSession) relayFromConnToQuic(cc *Connection, id string) {
	buf := make([]byte, 4096)
	for {
		n, err := cc.conn.Read(buf)
		if err != nil {
			s.closeStream(id, cc)
			return
		}
		uploadedBytes.Add(uint64(n))
		data := base64.StdEncoding.EncodeToString(buf[:n])
		msg := Message{Type: "data", ID: id, Data: data}
		if err := s.transport.send(&msg); err != nil {
			s.closeStream(id, cc)
			return
		}
	}
}

func (s *nodeSession) relayFromChanToConn(cc *Connection, id string) {
	for range cc.ready {
		for data := s.dequeue(cc); data != nil; data = s.dequeue(cc) {
			n, err := cc.conn.Write(data)
			downloadedBytes.Add(uint64(n))
			if err != nil {
				s.closeStream(id, cc)
				return
			}
		}
	}
}
