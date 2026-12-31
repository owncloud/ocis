package nats

import (
	"net"
	"strconv"
	"testing"
	"time"

	nserver "github.com/nats-io/nats-server/v2/server"
	natsgo "github.com/nats-io/nats.go"
)

// startServer starts a nats server with the given options on a free port.
// It returns the URL of the server.
func startServer(t *testing.T, opts ...NatsOption) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	_ = l.Close()

	o := &nserver.Options{Host: "127.0.0.1", Port: port, JetStream: true, StoreDir: t.TempDir(), NoLog: true, NoSigs: true}
	for _, opt := range opts {
		opt(o)
	}
	s, err := nserver.NewServer(o)
	if err != nil {
		t.Fatal(err)
	}
	go s.Start()
	if !s.ReadyForConnections(5 * time.Second) {
		t.Fatal("the nats server is not ready")
	}
	t.Cleanup(s.Shutdown)
	return "nats://127.0.0.1:" + strconv.Itoa(port)
}

func connect(url string, opts ...natsgo.Option) error {
	nc, err := natsgo.Connect(url, opts...)
	if err != nil {
		return err
	}
	nc.Close()
	return nil
}

func TestAuth(t *testing.T) {
	t.Run("the server requires the username and the password", func(t *testing.T) {
		url := startServer(t, Auth("ocis", "secret"))
		if err := connect(url); err == nil {
			t.Error("a client without credentials connects, want an error")
		}
		if err := connect(url, natsgo.UserInfo("ocis", "wrong")); err == nil {
			t.Error("a client with a wrong password connects, want an error")
		}
		if err := connect(url, natsgo.UserInfo("other", "secret")); err == nil {
			t.Error("a client with a wrong username connects, want an error")
		}
		if err := connect(url, natsgo.UserInfo("ocis", "secret")); err != nil {
			t.Errorf("a client with the correct credentials gets %v, want no error", err)
		}
	})

	t.Run("the server does not require authentication without a username", func(t *testing.T) {
		url := startServer(t, Auth("", ""))
		if err := connect(url); err != nil {
			t.Errorf("a client without credentials gets %v, want no error", err)
		}
	})
}
