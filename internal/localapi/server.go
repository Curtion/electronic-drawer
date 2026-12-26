package localapi

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/Curtion/electronic-drawer/internal/drawer"
)

type session struct {
	service  *drawer.Service
	handler  http.Handler
	requests sync.WaitGroup
}

// Server is controlled on the desktop thread. HTTP workers only access
// the current session, which may change while a request is running.
type Server struct {
	// Set OnWrite before Listen. It runs on the HTTP worker after a successful commit.
	OnWrite  func()
	http     *http.Server
	listener net.Listener
	mu       sync.Mutex
	current  *session
	draining sync.WaitGroup
}

// SetService publishes a connected database and takes ownership of closing it.
// In-flight requests keep their original session until they finish.
func (s *Server) SetService(service *drawer.Service) {
	next := &session{service: service, handler: newHandler(service, s.OnWrite)}
	s.mu.Lock()
	old := s.current
	s.current = next
	s.mu.Unlock()
	if old != nil && old.service != nil && old.service != service {
		s.draining.Go(func() {
			old.requests.Wait()
			old.service.Close()
		})
	}
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	session := s.current
	session.requests.Add(1)
	s.mu.Unlock()
	defer session.requests.Done()
	session.handler.ServeHTTP(w, r)
}

// Listen binds before persisting a new port, leaving the current listener
// and preferences intact if either step fails. Port 0 requests a test port.
func (s *Server) Listen(port uint16, persist func(uint16) error) error {
	addr := "127.0.0.1:" + strconv.Itoa(int(port))
	if s.http != nil && s.http.Addr == addr {
		if persist != nil {
			return persist(port)
		}
		return nil
	}
	ln, err := net.Listen("tcp4", addr)
	if err != nil {
		return errors.New("无法监听该端口，可能已被占用，请更换端口重试")
	}
	if persist != nil {
		if err := persist(port); err != nil {
			ln.Close()
			return err
		}
	}
	if s.current == nil {
		s.SetService(nil)
	}
	server := &http.Server{
		Addr: ln.Addr().String(), Handler: http.HandlerFunc(s.serve),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: 30 * time.Second,
	}
	if old := s.http; old != nil {
		old.SetKeepAlivesEnabled(false)
		s.listener.Close()
		s.draining.Go(func() { shutdown(old) })
	}
	s.http, s.listener = server, ln
	go server.Serve(ln)
	return nil
}

func (s *Server) Port() uint16 {
	if s.http == nil {
		return 0
	}
	return uint16(s.listener.Addr().(*net.TCPAddr).Port)
}

func (s *Server) Address() string {
	if s.http == nil {
		return ""
	}
	return "http://" + s.http.Addr
}

func shutdown(server *http.Server) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if server.Shutdown(ctx) != nil {
		server.Close()
	}
}

func (s *Server) Close() {
	if s.http != nil {
		s.listener.Close()
		shutdown(s.http)
		s.http = nil
	}
	s.SetService(nil)
	s.draining.Wait()
}
