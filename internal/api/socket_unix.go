//go:build !windows

package api

import (
	"net"
	"os"
	"time"
)

// listenSocket listens on the Unix socket, readable only by the user. The
// caller holds the lock, so a socket file left there is stale.
func listenSocket(d Dirs) (net.Listener, func(), error) {
	path := d.Socket()
	ln, err := listenUnix(path)
	if err != nil {
		return nil, nil, err
	}
	return ln, func() { os.Remove(path) }, nil
}

// listenDataSocket listens on the socket in the data folder too. It
// returns nil when the runtime folder is the same one, and an error when
// the data folder cannot hold a socket, where clients have the runtime
// folder's alone.
func listenDataSocket(d Dirs) (net.Listener, error) {
	if d.dataSocket() == d.Socket() {
		return nil, nil
	}
	return listenUnix(d.dataSocket())
}

func listenUnix(path string) (net.Listener, error) {
	if err := checkSocketPath(path); err != nil {
		return nil, err
	}
	_ = os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		ln.Close()
		return nil, err
	}
	return ln, nil
}

// dialSocket connects to the socket in the runtime folder, or else to the
// one in the data folder.
func dialSocket(d Dirs, timeout time.Duration) (net.Conn, error) {
	c, err := dialUnix(d.Socket(), timeout)
	if err != nil && d.dataSocket() != d.Socket() {
		if c, err := dialUnix(d.dataSocket(), timeout); err == nil {
			return c, nil
		}
	}
	return c, err
}

func dialUnix(path string, timeout time.Duration) (net.Conn, error) {
	if err := checkSocketPath(path); err != nil {
		return nil, err
	}
	return net.DialTimeout("unix", path, timeout)
}
