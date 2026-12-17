package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/nottherealsanta/inverse-meat-proxy/board"
	"github.com/nottherealsanta/inverse-meat-proxy/client"
	"github.com/tailscale/tailcat"
	"tailscale.com/tailcfg"
	"tailscale.com/types/logger"
)

func cmdHost(args []string) error {
	fs := flag.NewFlagSet("host", flag.ContinueOnError)
	data := fs.String("data", "./imp-board.jsonl", "JSONL file for persisted messages")
	name := fs.String("name", defaultBoardName(), "board name")
	local := fs.String("local", "127.0.0.1:7777", "local plain-HTTP listen address (empty disables)")
	keyName := fs.String("key", "", "saved tailcat key name (or path) for a stable address; empty is ephemeral")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("host: unexpected arguments: %v", fs.Args())
	}

	store, err := board.NewStore(*data)
	if err != nil {
		return fmt.Errorf("open board data: %w", err)
	}
	defer store.Close()
	handler := board.NewHandler(store, *name)

	var localLn net.Listener
	if *local != "" {
		localLn, err = net.Listen("tcp", *local)
		if err != nil {
			return fmt.Errorf("listen local %s: %w", *local, err)
		}
		defer localLn.Close()
		go func() {
			_ = http.Serve(localLn, handler)
		}()
	}

	var priv tailcat.PrivateKey
	var keyPath string
	var regionID tailcfg.DERPRegionID
	newKey := false
	if *keyName != "" {
		keyPath, err = client.KeyPath(*keyName)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(keyPath)
		switch {
		case err == nil:
			if err := json.Unmarshal(b, &priv); err != nil {
				return fmt.Errorf("parse key %s: %w", keyPath, err)
			}
			if priv.Private.IsZero() {
				return fmt.Errorf("key %s has no private key", keyPath)
			}
			if priv.Public.PresharedKey.IsZero() {
				priv.Public.PresharedKey = tailcat.NewPresharedKey()
			}
			if priv.Public.RegionID > 0 {
				regionID = priv.Public.RegionID
			}
		case os.IsNotExist(err):
			priv = *tailcat.NewPrivateKey()
			newKey = true
		default:
			return err
		}
	}

	if keyPath != "" && regionID == 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		dm, err := tailcat.FetchDERPMap(ctx, tailcat.ExpandForServer)
		if err == nil {
			regionID, err = tailcat.PickBestRegion(ctx, dm)
		}
		cancel()
		if err != nil {
			return fmt.Errorf("pick DERP region: %w", err)
		}
		if regionID == 0 {
			return errors.New("could not determine a DERP region")
		}
	}

	ln := newChanListener(tailcatAddr("tailcat"))
	s := &tailcat.Server{
		Key:          priv.Private,
		PresharedKey: priv.Public.PresharedKey,
		RegionID:     regionID,
		Logf:         logger.Discard,
		OnTCP: func(port uint16) func(net.Conn) {
			if port != 80 {
				return nil
			}
			return ln.Feed
		},
	}
	if err := s.Start(); err != nil {
		return fmt.Errorf("start tailcat server: %w", err)
	}
	defer s.Close()
	go func() {
		_ = http.Serve(ln, handler)
	}()

	addr := s.TailcatAddr()
	if keyPath != "" {
		if newKey {
			saved := tailcat.PrivateKey{
				Private: priv.Private,
				Public: tailcat.ConnInfo{
					ServerPublic:      tailcat.NodePublic{NodePublic: priv.Private.Public()},
					ServerDiscoPublic: tailcat.DiscoPublicForNode(priv.Private),
					PresharedKey:      priv.Public.PresharedKey,
					RegionID:          regionID,
				},
			}
			b, err := json.MarshalIndent(saved, "", "  ")
			if err == nil {
				b = append(b, '\n')
				if err = os.MkdirAll(filepath.Dir(keyPath), 0o700); err == nil {
					err = os.WriteFile(keyPath, b, 0o600)
				}
			}
			if err != nil {
				return fmt.Errorf("save key %s: %w", keyPath, err)
			}
		}
	}

	fmt.Printf("Board name: %s\n", *name)
	fmt.Printf("Invite address: %s\n", addr)
	if localLn != nil {
		fmt.Printf("Local URL: http://%s\n", localLn.Addr())
	}
	if keyPath != "" {
		fmt.Printf("Key file: %s (address stable across restarts)\n", keyPath)
	} else {
		fmt.Printf("Key: ephemeral (address changes on restart; pass --key NAME to keep it stable)\n")
	}
	fmt.Printf("Share this with the other human: imp join %s\n", addr)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()
	return nil
}

func defaultBoardName() string {
	if h, err := os.Hostname(); err == nil && h != "" {
		return h
	}
	return "imp-board"
}

type chanListener struct {
	conns  chan net.Conn
	closed chan struct{}
	once   sync.Once
	addr   net.Addr
}

func newChanListener(addr net.Addr) *chanListener {
	return &chanListener{
		conns:  make(chan net.Conn),
		closed: make(chan struct{}),
		addr:   addr,
	}
}

func (l *chanListener) Feed(c net.Conn) {
	select {
	case l.conns <- c:
	case <-l.closed:
		c.Close()
	}
}

func (l *chanListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *chanListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func (l *chanListener) Addr() net.Addr { return l.addr }

type stringAddr string

func (a stringAddr) Network() string { return "tailcat" }
func (a stringAddr) String() string  { return string(a) }

func tailcatAddr(s string) net.Addr { return stringAddr(s) }
