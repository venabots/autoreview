package control

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	// answerWithin is how long one exchange may take. The engine answers in
	// milliseconds, so a run that is silent for longer is stuck.
	answerWithin = 10 * time.Second
	// longestRequest keeps a stray writer from filling the run's memory.
	longestRequest = 64 << 10
)

// prefix is the start of the name of each socket of a repository. A socket's
// whole path has room for about a hundred bytes, so the name is a short hash
// and not the repository.
func prefix(slug string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(slug)))
	return hex.EncodeToString(sum[:4]) + "-"
}

// socketsIn is where the sockets are, under autoreview's state directory.
func socketsIn(stateDir string) string {
	return filepath.Join(stateDir, "run")
}

// Server answers the commands sent to one run.
type Server struct {
	listener net.Listener
}

// Listen answers each request for the repository slug with handle, until
// Close. handle can run on several goroutines at once.
func Listen(dir, slug string, handle func(Request) Reply) (*Server, error) {
	dir = socketsIn(dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	// Whoever can reach the socket can start agents as this person. The
	// directory is made private before the socket is in it: a mode set on
	// the socket itself would leave a moment when others can connect.
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, prefix(slug)+strconv.Itoa(os.Getpid()))
	// A run that was killed leaves its socket, and its pid can come again.
	_ = os.Remove(path)
	listener, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	go serve(listener, handle)
	return &Server{listener: listener}, nil
}

// Close stops answering and removes the socket.
func (s *Server) Close() error {
	return s.listener.Close()
}

func serve(listener net.Listener, handle func(Request) Reply) {
	for {
		conn, err := listener.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			// Out of file descriptors, most likely: wait for some to be freed.
			time.Sleep(100 * time.Millisecond)
			continue
		}
		go answer(conn, handle)
	}
}

func answer(conn net.Conn, handle func(Request) Reply) {
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(answerWithin))
	var request Request
	if err := json.NewDecoder(io.LimitReader(conn, longestRequest)).Decode(&request); err != nil {
		return
	}
	_ = json.NewEncoder(conn).Encode(handle(request))
}

// Runs is the sockets of the runs of a repository that are alive. A socket
// that a killed run left behind is removed.
func Runs(dir, slug string) ([]string, error) {
	dir = socketsIn(dir)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	live := []string{}
	for _, entry := range entries {
		id, ours := strings.CutPrefix(entry.Name(), prefix(slug))
		pid, err := strconv.Atoi(id)
		if !ours || err != nil {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		if !alive(pid) {
			_ = os.Remove(path)
			continue
		}
		live = append(live, path)
	}
	return live, nil
}

func alive(pid int) bool {
	process, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return !errors.Is(process.Signal(syscall.Signal(0)), os.ErrProcessDone)
}

// ErrGone says nothing listens on a socket: its run ended a moment ago, or
// was killed and another program has its pid now.
var ErrGone = errors.New("the run has ended")

// Send asks one run and waits for its answer.
func Send(ctx context.Context, path string, request Request) (Reply, error) {
	ctx, cancel := context.WithTimeout(ctx, answerWithin)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "unix", path)
	if errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, os.ErrNotExist) {
		return Reply{}, ErrGone
	}
	if err != nil {
		return Reply{}, err
	}
	defer func() { _ = conn.Close() }()
	// The deadline ends the wait for an answer, and so does an interrupt.
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	request.Until, _ = ctx.Deadline()
	if err := json.NewEncoder(conn).Encode(request); err != nil {
		return Reply{}, err
	}
	var reply Reply
	if err := json.NewDecoder(conn).Decode(&reply); err != nil {
		return Reply{}, fmt.Errorf("the run gave no answer: %w", err)
	}
	return reply, nil
}
