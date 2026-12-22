package control

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
)

// shortDir is a directory whose path leaves room for a socket's name.
func shortDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "autoreview-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func runs(t *testing.T, dir, slug string) []string {
	t.Helper()
	found, err := Runs(dir, slug)
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestARequestReachesTheRunOfItsRepositoryAndBringsBackTheAnswer(t *testing.T) {
	dir := shortDir(t)
	asked := make(chan Request, 1)
	server, err := Listen(dir, "Acme/Widgets", func(r Request) Reply {
		asked <- r
		return Reply{Done: true, Notes: []string{"stopped"}}
	})
	if err != nil {
		t.Fatal(err)
	}
	if other := runs(t, dir, "acme/gears"); len(other) != 0 {
		t.Errorf("another repository finds %q", other)
	}
	found := runs(t, dir, "acme/widgets")
	if len(found) != 1 {
		t.Fatalf("found %q, want one run", found)
	}
	info, err := os.Stat(filepath.Dir(found[0]))
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("the mode of the sockets' directory is %v (%v), want it private", info.Mode(), err)
	}
	reply, err := Send(context.Background(), found[0], Request{Do: Stop, PR: 4})
	if want := (Reply{Done: true, Notes: []string{"stopped"}}); err != nil || !reflect.DeepEqual(reply, want) {
		t.Errorf("reply %+v, %v; want %+v", reply, err, want)
	}
	if got := <-asked; got != (Request{Do: Stop, PR: 4}) {
		t.Errorf("the run was asked %+v", got)
	}
	if err := server.Close(); err != nil {
		t.Fatal(err)
	}
	if left := runs(t, dir, "acme/widgets"); len(left) != 0 {
		t.Errorf("a run that ended left %q", left)
	}
}

func TestTheSocketOfAKilledRunIsRemoved(t *testing.T) {
	dir := shortDir(t)
	child := exec.Command("true")
	if err := child.Run(); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(socketsIn(dir), prefix("acme/widgets")+strconv.Itoa(child.Process.Pid))
	if err := os.Mkdir(socketsIn(dir), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stale, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := runs(t, dir, "acme/widgets"); len(got) != 0 {
		t.Errorf("found %q, want none", got)
	}
	if _, err := os.Stat(stale); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the stale socket is still there: %v", err)
	}
}

func TestASocketNobodyListensOnIsARunThatEnded(t *testing.T) {
	path := filepath.Join(shortDir(t), "x.sock")
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	listener.SetUnlinkOnClose(false)
	_ = listener.Close()
	if _, err := Send(context.Background(), path, Request{Do: Stop, PR: 4}); !errors.Is(err, ErrGone) {
		t.Errorf("err = %v, want ErrGone", err)
	}
}
