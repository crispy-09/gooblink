// gooblinkbar is GoobLink's GoobBar plugin (dev.goob.link.bar): it connects to GoobBar's plugin socket and to the
// running GoobLink's control channel, and shows the phone's banners on the Touch Bar (internal/barplugin).
//
// Both connections are checked before a message is read: GoobBar must be code signed exactly as dev.goob.bar, and
// GoobLink exactly as dev.goob.link, by this program's own team, or, when it is signed with a certificate that has
// no Team ID, with that same certificate (the plugin is first-party, so its signer is GoobBar's: the same check the
// Swift SDK makes with its pinned team or certificate). An ad hoc build trusts no one; a goobdev build falls back to
// same-user checks for GoobLink only, never for GoobBar.
//
// Started by GoobBar (GOOBBAR_SOCKET set), it ends when GoobBar is gone after a few tries, as the Swift SDK does;
// started by hand or by GoobLink it keeps knocking every few seconds.
package main

import (
	"context"
	"errors"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	ms "goobkit/mediasource"

	"gooblink/internal/barplugin"
	"gooblink/internal/control"
)

const version = "0.1"

func socketPath() string {
	if p := os.Getenv("GOOBBAR_SOCKET"); p != "" {
		return p
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "Application Support", "GoobBar", "plugins.sock")
}

// exactly checks a connection against one identifier, not identifiers below it.
func exactly(c *net.UnixConn, checker ms.Checker, id string) error {
	if checker == nil {
		return errors.New("this build can't check who it talks to")
	}
	peer, err := checker.Check(c, []string{id})
	if err != nil {
		return err
	}
	if peer.Identifier != id && peer.Identifier != "" {
		return errors.New("signed as " + peer.Identifier + ", not " + id)
	}
	return nil
}

func dialBar() (*barplugin.Conn, error) {
	nc, err := net.DialTimeout("unix", socketPath(), 2*time.Second)
	if err != nil {
		return nil, err
	}
	uc := nc.(*net.UnixConn)
	var checker ms.Checker
	if ms.SystemChecker().Ready() == nil {
		checker = ms.SystemChecker()
	}
	if err := exactly(uc, checker, "dev.goob.bar"); err != nil {
		uc.Close()
		return nil, errors.New("the listener isn't GoobBar: " + err.Error())
	}
	return barplugin.NewConn(uc), nil
}

func feedLoop(ctx context.Context, p *barplugin.Plugin) {
	for ctx.Err() == nil {
		c, err := dialLink()
		if err == nil {
			sctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			_, err = c.Request(sctx, barplugin.Msg{"type": "subscribe", "topics": []string{"bar"}})
			cancel()
			if err == nil {
				log.Print("connected to GoobLink")
				p.SetFeed(c)
				select {
				case <-c.Done():
				case <-ctx.Done():
				}
				p.SetFeed(nil)
			}
			c.Close()
		}
		select {
		case <-time.After(3 * time.Second):
		case <-ctx.Done():
		}
	}
}

func dialLink() (*barplugin.Conn, error) {
	nc, err := net.DialTimeout("unix", filepath.Join(control.Folder("dev.goob.link"), control.SocketName), 2*time.Second)
	if err != nil {
		return nil, err
	}
	uc := nc.(*net.UnixConn)
	if err := exactly(uc, linkChecker(), "dev.goob.link"); err != nil {
		uc.Close()
		return nil, errors.New("the GoobLink that answered isn't trusted: " + err.Error())
	}
	return barplugin.NewConn(uc), nil
}

func main() {
	log.SetPrefix("gooblinkbar: ")
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	byHost := os.Getenv("GOOBBAR_SOCKET") != ""
	p := barplugin.New(func(s string) { log.Print(s) })
	go feedLoop(ctx, p)
	failures := 0
	for ctx.Err() == nil {
		bar, err := dialBar()
		if err == nil {
			hctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			var grants map[string]bool
			grants, err = barplugin.Hello(hctx, bar, version)
			cancel()
			if err == nil {
				log.Print("connected to GoobBar")
				failures = 0
				p.Run(ctx, bar, grants)
				bar.Close()
				if byHost {
					return // GoobBar starts us again if it wants us
				}
				continue
			}
			bar.Close()
			var re *barplugin.RemoteError
			if errors.As(err, &re) {
				log.Print("GoobBar refused: " + re.Message)
				if byHost {
					return
				}
				sleep(ctx, 10*time.Second) // waiting for the user: don't knock every 3 s
				continue
			}
		}
		log.Print(err)
		failures++
		if byHost && failures > 5 {
			return
		}
		sleep(ctx, 3*time.Second)
	}
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-time.After(d):
	case <-ctx.Done():
	}
}
