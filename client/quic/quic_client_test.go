package quic

import (
	"errors"
	"net"
	"testing"
	"time"
)

func TestRetryDelayForAttempt(t *testing.T) {
	tests := []struct {
		name     string
		attempts int
		want     time.Duration
	}{
		{name: "first failure", attempts: 0, want: quickRetryDelay},
		{name: "second failure", attempts: 1, want: quickRetryDelay},
		{name: "third failure", attempts: 2, want: longRetryDelay},
		{name: "later failure", attempts: 20, want: longRetryDelay},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := retryDelayForAttempt(tt.attempts); got != tt.want {
				t.Fatalf("retryDelayForAttempt(%d) = %s, want %s", tt.attempts, got, tt.want)
			}
		})
	}
}

func TestReadMessageFromTransportTimesOut(t *testing.T) {
	reader, writer := net.Pipe()
	defer reader.Close()
	defer writer.Close()

	var msg Message
	err := readMessageFromTransport(&msg, nil, reader, 20*time.Millisecond)
	if err == nil {
		t.Fatal("readMessageFromTransport succeeded without receiving a message")
	}

	var netErr net.Error
	if !errors.As(err, &netErr) || !netErr.Timeout() {
		t.Fatalf("readMessageFromTransport error = %v, want a network timeout", err)
	}
}
