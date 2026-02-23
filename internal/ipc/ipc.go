package ipc

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"

	"github.com/nstrayer/watcher-on-the-wall/internal/paths"
)

// Server listens on a Unix domain socket and pushes events to connected clients.
type Server struct {
	listener net.Listener
	path     string
	mu       sync.Mutex
	clients  map[net.Conn]struct{}
	incoming chan Message
}

// NewServer creates an IPC server at the global socket path.
func NewServer() (*Server, error) {
	sockPath, err := paths.SocketPath()
	if err != nil {
		return nil, fmt.Errorf("resolving socket path: %w", err)
	}

	// Ensure the directory exists (owner-only access).
	if err := os.MkdirAll(filepath.Dir(sockPath), 0o700); err != nil {
		return nil, fmt.Errorf("creating socket directory: %w", err)
	}

	// Remove stale socket file.
	_ = os.Remove(sockPath)

	listener, err := net.Listen("unix", sockPath)
	if err != nil {
		return nil, fmt.Errorf("listening on socket: %w", err)
	}

	// Restrict socket permissions to owner only.
	if err := os.Chmod(sockPath, 0o600); err != nil {
		listener.Close()
		return nil, fmt.Errorf("setting socket permissions: %w", err)
	}

	return &Server{
		listener: listener,
		path:     sockPath,
		clients:  make(map[net.Conn]struct{}),
		incoming: make(chan Message, 64),
	}, nil
}

// Accept starts accepting client connections in the background.
func (s *Server) Accept() {
	go func() {
		for {
			conn, err := s.listener.Accept()
			if err != nil {
				return // listener closed
			}
			s.mu.Lock()
			s.clients[conn] = struct{}{}
			s.mu.Unlock()

			go s.readClient(conn)
		}
	}()
}

// readClient reads messages from a connected client.
func (s *Server) readClient(conn net.Conn) {
	defer func() {
		s.mu.Lock()
		delete(s.clients, conn)
		s.mu.Unlock()
		conn.Close()
	}()

	scanner := bufio.NewScanner(conn)
	for scanner.Scan() {
		var msg Message
		if err := json.Unmarshal(scanner.Bytes(), &msg); err != nil {
			continue
		}
		s.incoming <- msg
	}
}

// Incoming returns the channel of messages received from clients.
func (s *Server) Incoming() <-chan Message {
	return s.incoming
}

// Broadcast sends a message to all connected clients.
func (s *Server) Broadcast(msg Message) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("marshaling message: %w", err)
	}
	data = append(data, '\n')

	s.mu.Lock()
	defer s.mu.Unlock()

	for conn := range s.clients {
		if _, err := conn.Write(data); err != nil {
			conn.Close()
			delete(s.clients, conn)
		}
	}
	return nil
}

// Close shuts down the server and cleans up the socket file.
func (s *Server) Close() error {
	err := s.listener.Close()
	_ = os.Remove(s.path)
	s.mu.Lock()
	for conn := range s.clients {
		conn.Close()
	}
	s.mu.Unlock()
	return err
}

// Client connects to the IPC server.
type Client struct {
	conn     net.Conn
	incoming chan Message
}

// NewClient connects to the IPC server at the global socket path.
func NewClient() (*Client, error) {
	sockPath, err := paths.SocketPath()
	if err != nil {
		return nil, fmt.Errorf("resolving socket path: %w", err)
	}
	conn, err := net.Dial("unix", sockPath)
	if err != nil {
		return nil, fmt.Errorf("connecting to daemon: %w", err)
	}

	c := &Client{
		conn:     conn,
		incoming: make(chan Message, 64),
	}

	go c.readLoop()
	return c, nil
}

// readLoop reads messages from the server.
func (c *Client) readLoop() {
	defer close(c.incoming)
	scanner := bufio.NewScanner(c.conn)
	for scanner.Scan() {
		var msg Message
		if err := json.Unmarshal(scanner.Bytes(), &msg); err != nil {
			continue
		}
		c.incoming <- msg
	}
}

// Incoming returns the channel of messages received from the server.
func (c *Client) Incoming() <-chan Message {
	return c.incoming
}

// Send sends a message to the server.
func (c *Client) Send(msg Message) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("marshaling message: %w", err)
	}
	data = append(data, '\n')
	_, err = c.conn.Write(data)
	return err
}

// Close disconnects from the server.
func (c *Client) Close() error {
	return c.conn.Close()
}
