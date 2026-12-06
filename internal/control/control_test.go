//go:build goobdev

package control

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	ms "goobkit/mediasource"
)

func dir(t *testing.T) string {
	d, err := os.MkdirTemp("", "glc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	return filepath.Join(d, "run")
}

func TestRequestsRepliesAndEvents(t *testing.T) {
	d := dir(t)
	s, err := Listen(d, ms.SameUserOnly(), nil, func(m Msg, sub func([]string)) (Msg, error) {
		switch m["type"] {
		case "status":
			return Msg{"link": "ready"}, nil
		case "subscribe":
			sub([]string{"bar"})
			return nil, nil
		}
		return nil, Errf("unsupported", "No %v", m["type"])
	}, func(s string) { t.Log(s) })
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if st, _ := os.Stat(d); st.Mode().Perm() != 0o700 {
		t.Fatalf("folder mode %v", st.Mode())
	}
	if st, _ := os.Stat(filepath.Join(d, SocketName)); st.Mode().Perm() != 0o600 {
		t.Fatalf("socket mode %v", st.Mode())
	}
	if _, err := Listen(d, ms.SameUserOnly(), nil, nil, nil); err == nil {
		t.Fatal("a second server took the socket")
	}
	c, err := Dial(d, ms.SameUserOnly(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	r, err := c.Request(ctx, Msg{"type": "status"})
	if err != nil || r["link"] != "ready" {
		t.Fatalf("%v %v", r, err)
	}
	_, err = c.Request(ctx, Msg{"type": "nope"})
	var e *Error
	if !errors.As(err, &e) || e.Code != "unsupported" {
		t.Fatalf("%v", err)
	}
	if s.Subscribers("bar") {
		t.Fatal("subscribed before asking")
	}
	if _, err := c.Request(ctx, Msg{"type": "subscribe"}); err != nil {
		t.Fatal(err)
	}
	s.Publish("other", Msg{"type": "x"})
	s.Publish("bar", Msg{"type": "banner", "title": "t"})
	select {
	case ev := <-c.Events():
		if ev["type"] != "banner" {
			t.Fatalf("%v", ev)
		}
	case <-ctx.Done():
		t.Fatal("no event")
	}
}

func TestStaleSocketReplacedAndNoCheckerRefuses(t *testing.T) {
	d := dir(t)
	os.MkdirAll(d, 0o700)
	os.WriteFile(filepath.Join(d, SocketName), nil, 0o600) // left by a copy that ended
	s, err := Listen(d, nil, nil, func(Msg, func([]string)) (Msg, error) { return nil, nil }, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	c, err := Dial(d, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := c.Request(ctx, Msg{"type": "status"}); err == nil {
		t.Fatal("a server that can't check peers answered")
	}
}

func TestOpenFolderRefused(t *testing.T) {
	d := dir(t)
	os.MkdirAll(d, 0o755)
	os.Chmod(d, 0o755)
	if _, err := Listen(d, ms.SameUserOnly(), nil, nil, nil); err == nil {
		t.Fatal("listened in a folder others can read")
	}
}

func TestNotRunning(t *testing.T) {
	if _, err := Dial(dir(t), nil, nil); !errors.Is(err, ErrNotRunning) {
		t.Fatal(err)
	}
}
