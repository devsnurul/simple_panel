// Package agentproto defines what the control plane and the agent say to each
// other. Both sides validate everything they receive.
package agentproto

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
)

const (
	EnrollPath  = "/api/v1/agent/enroll"
	ConnectPath = "/api/v1/agent/connect"

	HeartbeatInterval = 15 * time.Second
	// SilenceLimit is how long the control plane waits before dropping a connection.
	SilenceLimit   = 3 * HeartbeatInterval
	MaxMessageSize = 1 << 20
)

type MessageType string

const (
	Challenge MessageType = "challenge"
	Hello     MessageType = "hello"
	Welcome   MessageType = "welcome"
	Heartbeat MessageType = "heartbeat"
	Request   MessageType = "request"
	Response  MessageType = "response"
)

// Message is the envelope of everything sent over the connection. ID,
// Operation and Error are used by requests and responses only.
type Message struct {
	Type      MessageType     `json:"type"`
	ID        string          `json:"id,omitempty"`
	Operation string          `json:"operation,omitempty"`
	Error     string          `json:"error,omitempty"`
	Payload   json.RawMessage `json:"payload,omitempty"`
}

type ChallengePayload struct {
	Nonce string `json:"nonce"`
}

type HelloPayload struct {
	ServerID     int64      `json:"server_id"`
	Signature    []byte     `json:"signature"`
	Version      string     `json:"version"`
	Capabilities []string   `json:"capabilities"`
	System       SystemInfo `json:"system"`
}

func (h HelloPayload) Validate() error {
	if len(h.Capabilities) > 200 || !short(h.Version) || !short(h.Capabilities...) {
		return errors.New("invalid agent description")
	}
	return h.System.Validate()
}

type EnrollRequest struct {
	Token     string `json:"token"`
	PublicKey []byte `json:"public_key"`
	Signature []byte `json:"signature"`
}

type EnrollResponse struct {
	ServerID int64 `json:"server_id"`
}

// The prefixes keep a signature made for one purpose from being used for another.

func EnrollmentProof(token string, publicKey []byte) []byte {
	return []byte("simplepanel-enroll-v1\n" + token + "\n" + base64.StdEncoding.EncodeToString(publicKey))
}

func ConnectionProof(nonce string, serverID int64) []byte {
	return []byte("simplepanel-connect-v1\n" + nonce + "\n" + strconv.FormatInt(serverID, 10))
}

// Verify is ed25519.Verify without the panic on a key of the wrong size.
func Verify(publicKey, message, signature []byte) bool {
	return len(publicKey) == ed25519.PublicKeySize && ed25519.Verify(publicKey, message, signature)
}

type SystemInfo struct {
	Hostname string `json:"hostname"`
	OS       string `json:"os"`
	Kernel   string `json:"kernel"`
	Arch     string `json:"arch"`
	CPUs     int    `json:"cpus"`
}

func (s SystemInfo) Validate() error {
	if s.CPUs < 0 || s.CPUs > 1<<16 || !short(s.Hostname, s.OS, s.Kernel, s.Arch) {
		return errors.New("invalid system information")
	}
	return nil
}

type Metrics struct {
	CPUPercent    float64 `json:"cpu_percent"`
	Load1         float64 `json:"load1"`
	MemoryTotal   int64   `json:"memory_total"`
	MemoryUsed    int64   `json:"memory_used"`
	DiskTotal     int64   `json:"disk_total"`
	DiskUsed      int64   `json:"disk_used"`
	NetworkRx     int64   `json:"network_rx"` // bytes per second
	NetworkTx     int64   `json:"network_tx"` // bytes per second
	UptimeSeconds int64   `json:"uptime_seconds"`
}

func (m Metrics) Validate() error {
	if m.CPUPercent < 0 || m.CPUPercent > 100 || m.Load1 < 0 || m.Load1 > 1e6 ||
		m.MemoryTotal <= 0 || m.MemoryUsed < 0 || m.MemoryUsed > m.MemoryTotal ||
		m.DiskTotal <= 0 || m.DiskUsed < 0 || m.DiskUsed > m.DiskTotal ||
		m.NetworkRx < 0 || m.NetworkTx < 0 || m.UptimeSeconds < 0 {
		return errors.New("invalid metrics")
	}
	return nil
}

func (m Metrics) MemoryPercent() float64 { return 100 * float64(m.MemoryUsed) / float64(m.MemoryTotal) }
func (m Metrics) DiskPercent() float64   { return 100 * float64(m.DiskUsed) / float64(m.DiskTotal) }

// short reports whether every string is storable and of reasonable length.
func short(values ...string) bool {
	for _, v := range values {
		if len(v) > 256 || strings.ContainsRune(v, 0) {
			return false
		}
	}
	return true
}
