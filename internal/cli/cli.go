package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	log "github.com/sirupsen/logrus"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// Config holds the bridge configuration
type Config struct {
	WebSocketURL string
	AuthToken    string
	TCPAddress   string
	UDPAddress   string
	Logger       *log.Entry
	Say          func(line string)
}

var (
	ErrSignedOut = errors.New("you were signed out. Run the command again to sign in")
	ErrNoPilot   = errors.New("you can't fly this drone. Ask an admin of its organisation to make you a pilot")
)

const (
	controlPrefix = 0x00
	relayStatus   = 0x01
	longestWait   = 30 * time.Second
)

// Bridge represents a MAVLink WebSocket-to-TCP/UDP bridge
type Bridge struct {
	config *Config
	logger *log.Entry

	// WebSocket connection
	wsConn  *websocket.Conn
	wsMutex sync.Mutex
	said    string

	// TCP listener
	tcpListener net.Listener
	tcpClients  map[string]net.Conn
	tcpMutex    sync.RWMutex

	// UDP listener
	udpConn    *net.UDPConn
	udpClients map[string]*net.UDPAddr
	udpMutex   sync.RWMutex

	// Control
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
	failed chan error
}

// New creates a new MAVLink bridge
func New(config *Config) (*Bridge, error) {
	if config.Logger == nil {
		config.Logger = log.WithField("component", "bridge")
	}

	ctx, cancel := context.WithCancel(context.Background())

	return &Bridge{
		config:     config,
		logger:     config.Logger,
		tcpClients: make(map[string]net.Conn),
		udpClients: make(map[string]*net.UDPAddr),
		ctx:        ctx,
		cancel:     cancel,
		failed:     make(chan error, 1),
	}, nil
}

// Start starts the bridge
func (b *Bridge) Start() error {
	// Connect to WebSocket
	if err := b.connectWebSocket(); err != nil {
		return err
	}

	// Start TCP listener if configured
	if b.config.TCPAddress != "" {
		if err := b.startTCPListener(); err != nil {
			return fmt.Errorf("%w. Choose another port with --tcp", err)
		}
	}

	// Start UDP listener if configured
	if b.config.UDPAddress != "" {
		if err := b.startUDPListener(); err != nil {
			return fmt.Errorf("%w. Choose another port with --udp", err)
		}
	}

	// Start WebSocket reader
	b.wg.Add(1)
	go b.readWebSocket()

	return nil
}

// Stop stops the bridge
func (b *Bridge) Stop() error {
	b.cancel()

	// Close WebSocket
	b.wsMutex.Lock()
	if b.wsConn != nil {
		_ = b.wsConn.Close()
	}
	b.wsMutex.Unlock()

	// Close TCP listener and clients
	if b.tcpListener != nil {
		_ = b.tcpListener.Close()
	}
	b.tcpMutex.Lock()
	for _, conn := range b.tcpClients {
		_ = conn.Close()
	}
	b.tcpMutex.Unlock()

	// Close UDP listener
	if b.udpConn != nil {
		_ = b.udpConn.Close()
	}

	// Wait for goroutines
	b.wg.Wait()

	return nil
}

func (b *Bridge) Failed() <-chan error { return b.failed }

// connectWebSocket connects to the WebSocket endpoint
func (b *Bridge) connectWebSocket() error {
	b.logger.WithField("url", b.config.WebSocketURL).Debug("Connecting to WebSocket")

	// Create WebSocket dialer with auth header
	header := http.Header{}
	if b.config.AuthToken != "" {
		header.Add("Authorization", "Bearer "+b.config.AuthToken)
	}

	dialer := websocket.Dialer{
		HandshakeTimeout: 10 * time.Second,
	}

	conn, resp, err := dialer.DialContext(b.ctx, b.config.WebSocketURL, header)
	if err != nil {
		return refusal(resp, err)
	}

	b.wsMutex.Lock()
	defer b.wsMutex.Unlock()
	if b.ctx.Err() != nil {
		_ = conn.Close()
		return b.ctx.Err()
	}
	b.wsConn = conn
	return nil
}

// startTCPListener starts the TCP listener
func (b *Bridge) startTCPListener() error {
	listener, err := net.Listen("tcp", b.config.TCPAddress)
	if err != nil {
		return fmt.Errorf("could not use %s, another program may have it: %w", b.config.TCPAddress, err)
	}

	b.tcpListener = listener
	b.logger.WithField("address", b.config.TCPAddress).Debug("TCP listener started")

	b.wg.Add(1)
	go b.acceptTCPConnections()

	return nil
}

// acceptTCPConnections accepts incoming TCP connections
func (b *Bridge) acceptTCPConnections() {
	defer b.wg.Done()

	for {
		conn, err := b.tcpListener.Accept()
		if err != nil {
			select {
			case <-b.ctx.Done():
				return
			default:
				b.logger.WithError(err).Error("TCP accept error")
				continue
			}
		}

		clientAddr := conn.RemoteAddr().String()
		b.config.Say("✓ Ground station connected")

		b.tcpMutex.Lock()
		b.tcpClients[clientAddr] = conn
		b.tcpMutex.Unlock()

		b.wg.Add(1)
		go b.handleTCPClient(conn)
	}
}

// handleTCPClient handles a TCP client connection
func (b *Bridge) handleTCPClient(conn net.Conn) {
	defer b.wg.Done()
	clientAddr := conn.RemoteAddr().String()
	logger := b.logger.WithField("tcp_client", clientAddr)

	defer func() {
		_ = conn.Close()
		b.tcpMutex.Lock()
		delete(b.tcpClients, clientAddr)
		b.tcpMutex.Unlock()
		if b.ctx.Err() == nil {
			b.config.Say("Ground station disconnected")
		}
	}()

	// Read from TCP client and forward to WebSocket
	buf := make([]byte, 4096)
	for {
		select {
		case <-b.ctx.Done():
			return
		default:
		}

		n, err := conn.Read(buf)
		if err != nil {
			if err != io.EOF {
				logger.WithError(err).Debug("TCP read error")
			}
			return
		}

		// Forward to WebSocket
		if err := b.writeToWebSocket(buf[:n]); err != nil {
			logger.WithError(err).Debug("Failed to forward TCP data to WebSocket")
		}
	}
}

// startUDPListener starts the UDP listener
func (b *Bridge) startUDPListener() error {
	addr, err := net.ResolveUDPAddr("udp", b.config.UDPAddress)
	if err != nil {
		return fmt.Errorf("failed to resolve UDP address %s: %w", b.config.UDPAddress, err)
	}

	conn, err := net.ListenUDP("udp", addr)
	if err != nil {
		return fmt.Errorf("could not use %s, another program may have it: %w", b.config.UDPAddress, err)
	}

	b.udpConn = conn
	b.logger.WithField("address", b.config.UDPAddress).Debug("UDP listener started")

	b.wg.Add(1)
	go b.readUDP()

	return nil
}

// readUDP reads from UDP and forwards to WebSocket
func (b *Bridge) readUDP() {
	defer b.wg.Done()

	buf := make([]byte, 4096)
	for {
		select {
		case <-b.ctx.Done():
			return
		default:
		}

		n, addr, err := b.udpConn.ReadFromUDP(buf)
		if err != nil {
			select {
			case <-b.ctx.Done():
				return
			default:
				b.logger.WithError(err).Error("UDP read error")
				continue
			}
		}

		// Track UDP client
		clientAddr := addr.String()
		b.udpMutex.Lock()
		if _, exists := b.udpClients[clientAddr]; !exists {
			b.udpClients[clientAddr] = addr
			b.config.Say("✓ Ground station connected")
		}
		b.udpMutex.Unlock()

		// Forward to WebSocket
		if err := b.writeToWebSocket(buf[:n]); err != nil {
			b.logger.WithError(err).Debug("Failed to forward UDP data to WebSocket")
		}
	}
}

// readWebSocket reads from WebSocket and forwards to TCP/UDP clients
func (b *Bridge) readWebSocket() {
	defer b.wg.Done()

	for {
		select {
		case <-b.ctx.Done():
			return
		default:
		}

		// Check if WebSocket is connected before attempting to read
		b.wsMutex.Lock()
		conn := b.wsConn
		b.wsMutex.Unlock()

		msgType, data, err := conn.ReadMessage()
		if err != nil {
			if b.ctx.Err() != nil {
				return
			}
			b.logger.WithError(err).Debug("WebSocket read error")
			b.report("Lost the connection to Aircast. Trying again...")
			if err := b.reconnectWebSocket(); err != nil {
				if b.ctx.Err() == nil {
					b.failed <- err
				}
				return
			}
			continue
		}

		// Step 9: Trace CLI WebSocket read
		tracer := otel.Tracer("aircast-cli/bridge")
		ctx, span := tracer.Start(context.Background(), "mavlink.cli.websocket_read",
			trace.WithAttributes(
				attribute.String("direction", "api_to_cli"),
				attribute.Int("mavlink.bytes", len(data)),
				attribute.Int("ws.message_type", msgType),
			),
		)

		b.logger.WithFields(log.Fields{
			"msg_type": msgType,
			"bytes":    len(data),
			"trace_id": span.SpanContext().TraceID().String(),
		}).Debug("CLI received message from WebSocket")

		// Only process binary messages
		if msgType != websocket.BinaryMessage {
			b.logger.Debug("Ignoring non-binary WebSocket message")
			span.SetStatus(codes.Error, "non-binary message")
			span.End()
			continue
		}

		if len(data) > 1 && data[0] == controlPrefix {
			b.reportStatus(data[1], data[2:])
			span.End()
			continue
		}

		span.SetStatus(codes.Ok, "received MAVLink data from API")
		span.End()
		_ = ctx

		// Step 10: Trace CLI TCP write
		// Forward to all TCP clients
		b.tcpMutex.RLock()
		for clientAddr, conn := range b.tcpClients {
			_, tcpSpan := tracer.Start(ctx, "mavlink.cli.tcp_write",
				trace.WithAttributes(
					attribute.String("direction", "cli_to_mavproxy"),
					attribute.Int("mavlink.bytes", len(data)),
					attribute.String("client.addr", clientAddr),
					attribute.String("transport", "tcp"),
				),
			)

			n, err := conn.Write(data)
			if err != nil {
				b.logger.WithError(err).WithField("client", clientAddr).Debug("Failed to write to TCP client")
				tcpSpan.RecordError(err)
				tcpSpan.SetStatus(codes.Error, "tcp write failed")
			} else {
				b.logger.WithFields(log.Fields{
					"client":   clientAddr,
					"bytes":    n,
					"trace_id": tcpSpan.SpanContext().TraceID().String(),
				}).Debug("CLI wrote data to TCP client")
				tcpSpan.SetAttributes(attribute.Int("bytes_written", n))
				tcpSpan.SetStatus(codes.Ok, "data sent to MAVProxy")
			}
			tcpSpan.End()
		}
		b.tcpMutex.RUnlock()

		// Forward to all UDP clients
		if b.udpConn != nil {
			b.udpMutex.RLock()
			for clientAddr, addr := range b.udpClients {
				_, udpSpan := tracer.Start(ctx, "mavlink.cli.udp_write",
					trace.WithAttributes(
						attribute.String("direction", "cli_to_gcs"),
						attribute.Int("mavlink.bytes", len(data)),
						attribute.String("client.addr", clientAddr),
						attribute.String("transport", "udp"),
					),
				)

				n, err := b.udpConn.WriteToUDP(data, addr)
				if err != nil {
					b.logger.WithError(err).WithField("client", clientAddr).Error("Failed to write to UDP client")
					udpSpan.RecordError(err)
					udpSpan.SetStatus(codes.Error, "udp write failed")
				} else {
					b.logger.WithFields(log.Fields{
						"client":   clientAddr,
						"bytes":    n,
						"trace_id": udpSpan.SpanContext().TraceID().String(),
					}).Debug("CLI wrote data to UDP client")
					udpSpan.SetAttributes(attribute.Int("bytes_written", n))
					udpSpan.SetStatus(codes.Ok, "data sent to GCS")
				}
				udpSpan.End()
			}
			b.udpMutex.RUnlock()
		}
	}
}

// writeToWebSocket writes data to the WebSocket
func (b *Bridge) writeToWebSocket(data []byte) error {
	b.wsMutex.Lock()
	defer b.wsMutex.Unlock()

	if b.wsConn == nil {
		return fmt.Errorf("WebSocket not connected")
	}

	return b.wsConn.WriteMessage(websocket.BinaryMessage, data)
}

// reconnectWebSocket attempts to reconnect to the WebSocket
func (b *Bridge) reconnectWebSocket() error {
	// Close old connection
	b.wsMutex.Lock()
	if b.wsConn != nil {
		_ = b.wsConn.Close()
		b.wsConn = nil
	}
	b.wsMutex.Unlock()

	for wait := time.Second; ; wait = min(2*wait, longestWait) {
		select {
		case <-b.ctx.Done():
			return b.ctx.Err()
		case <-time.After(wait):
		}
		err := b.connectWebSocket()
		if err == nil || errors.Is(err, ErrSignedOut) || errors.Is(err, ErrNoPilot) {
			return err
		}
		b.logger.WithError(err).Debug("Failed to reconnect WebSocket")
	}
}

func refusal(resp *http.Response, err error) error {
	switch {
	case resp != nil && resp.StatusCode == http.StatusUnauthorized:
		return ErrSignedOut
	case resp != nil && resp.StatusCode == http.StatusForbidden:
		return ErrNoPilot
	case resp != nil:
		return fmt.Errorf("the server answered %s", resp.Status)
	}
	return fmt.Errorf("could not reach Aircast, check your internet connection: %w", err)
}

func (b *Bridge) reportStatus(kind byte, body []byte) {
	var status struct {
		DroneOnline bool `json:"agent_connected"`
	}
	if kind != relayStatus || json.Unmarshal(body, &status) != nil {
		return
	}
	if status.DroneOnline {
		b.report("✓ Your drone is online")
		return
	}
	b.report("Your drone is offline. Waiting for it to connect to the internet...")
}

func (b *Bridge) report(line string) {
	if line == b.said {
		return
	}
	b.said = line
	b.config.Say(line)
}
