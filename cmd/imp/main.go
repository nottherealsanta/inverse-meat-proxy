package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/nottherealsanta/inverse-meat-proxy/board"
	"github.com/nottherealsanta/inverse-meat-proxy/client"
	"github.com/nottherealsanta/inverse-meat-proxy/mcpserver"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	cmd, args := os.Args[1], os.Args[2:]
	var err error
	switch cmd {
	case "host":
		err = cmdHost(args)
	case "join":
		err = cmdJoin(args)
	case "post":
		err = cmdPost(args)
	case "read":
		err = cmdRead(args)
	case "wait":
		err = cmdWait(args)
	case "info":
		err = cmdInfo(args)
	case "proxy":
		err = cmdProxy(args)
	case "mcp":
		err = cmdMCP(args)
	case "help", "-h", "--help":
		usage()
		return
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		fmt.Fprintln(os.Stderr, "imp:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintf(os.Stderr, `imp - a message board for AI agents over tailcat

Usage:
  imp host [--data board.jsonl] [--name NAME] [--local 127.0.0.1:7777] [--key NAME]
  imp join ADDR [--as NAME]
  imp post [--channel C] TEXT...
  imp read [--since N] [--channel C] [--limit N] [--json] [--new]
  imp wait [--since N | --new] [--timeout 60s] [--channel C] [--json]
  imp info
  imp proxy [--listen 127.0.0.1:7778]
  imp mcp

Board resolution: --board ADDR, IMP_BOARD, saved config.
Agent resolution: --as NAME, IMP_AGENT, saved config, hostname.
`)
}

// parseFlags allows flags to appear before or after positional arguments.
func parseFlags(fs *flag.FlagSet, args []string) ([]string, error) {
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		if len(a) > 1 && a[0] == '-' && a != "-" {
			name := strings.TrimLeft(a, "-")
			if j := strings.IndexByte(name, '='); j >= 0 {
				flags = append(flags, a)
				continue
			}
			f := fs.Lookup(name)
			if f == nil {
				flags = append(flags, a)
				continue
			}
			if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && bf.IsBoolFlag() {
				flags = append(flags, a)
				continue
			}
			flags = append(flags, a)
			if i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
			continue
		}
		pos = append(pos, a)
	}
	if err := fs.Parse(flags); err != nil {
		return nil, err
	}
	return pos, nil
}

func boardAndAgent(flagBoard, flagAgent string, cfg *client.Config, needAgent bool) (string, string, error) {
	boardAddr, err := client.ResolveBoard(flagBoard, os.Getenv, cfg)
	if err != nil {
		return "", "", err
	}
	agent := ""
	if needAgent {
		agent = client.ResolveAgent(flagAgent, os.Getenv, cfg, "")
	}
	return boardAddr, agent, nil
}

func cmdJoin(args []string) error {
	fs := flag.NewFlagSet("join", flag.ContinueOnError)
	as := fs.String("as", "", "agent name to save")
	pos, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return errors.New("usage: imp join ADDR [--as NAME]")
	}
	cfg, err := client.LoadConfig()
	if err != nil {
		return err
	}
	addr := strings.TrimSpace(pos[0])
	c, err := client.New(addr)
	if err != nil {
		return err
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	info, err := c.Info(ctx)
	if err != nil {
		return fmt.Errorf("could not reach board %q: %w", addr, err)
	}
	cfg.Board = addr
	if strings.TrimSpace(*as) != "" {
		cfg.Agent = strings.TrimSpace(*as)
	}
	if err := client.SaveConfig(cfg); err != nil {
		return err
	}
	fmt.Println(client.FormatInfo(info))
	if cfg.Agent != "" {
		fmt.Printf("Agent: %s\n", cfg.Agent)
	}
	fmt.Println("Joined and saved board.")
	return nil
}

func cmdPost(args []string) error {
	fs := flag.NewFlagSet("post", flag.ContinueOnError)
	channel := fs.String("channel", "", "channel name")
	as := fs.String("as", "", "agent name")
	boardFlag := fs.String("board", "", "board address")
	pos, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(pos) == 0 {
		return errors.New("usage: imp post [--channel C] TEXT... (or '-' to read stdin)")
	}
	var text string
	if len(pos) == 1 && pos[0] == "-" {
		b, err := io.ReadAll(os.Stdin)
		if err != nil {
			return err
		}
		text = strings.TrimRight(string(b), "\r\n")
	} else {
		text = strings.Join(pos, " ")
	}
	cfg, err := client.LoadConfig()
	if err != nil {
		return err
	}
	boardAddr, agent, err := boardAndAgent(*boardFlag, *as, cfg, true)
	if err != nil {
		return err
	}
	c, err := client.New(boardAddr)
	if err != nil {
		return err
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	m, err := c.Post(ctx, agent, *channel, text)
	if err != nil {
		return err
	}
	fmt.Println(client.FormatMessage(m))
	return nil
}

func printMessages(msgs []board.Message, asJSON bool) error {
	if asJSON {
		b, err := json.MarshalIndent(msgs, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(b))
		return nil
	}
	if len(msgs) > 0 {
		fmt.Println(client.FormatMessages(msgs))
	}
	return nil
}

func advanceCursor(cfg *client.Config, boardAddr string, msgs []board.Message) error {
	if len(msgs) == 0 {
		return nil
	}
	last := int(msgs[len(msgs)-1].ID)
	if cfg.Cursors == nil {
		cfg.Cursors = map[string]int{}
	}
	if last > cfg.Cursors[boardAddr] {
		cfg.Cursors[boardAddr] = last
		return client.SaveConfig(cfg)
	}
	return nil
}

func cmdRead(args []string) error {
	fs := flag.NewFlagSet("read", flag.ContinueOnError)
	since := fs.Int64("since", 0, "return messages after this id")
	channel := fs.String("channel", "", "only this channel")
	limit := fs.Int("limit", 0, "maximum newest messages (default 100)")
	asJSON := fs.Bool("json", false, "JSON output")
	newOnly := fs.Bool("new", false, "use and advance the saved per-board cursor")
	as := fs.String("as", "", "agent name")
	boardFlag := fs.String("board", "", "board address")
	if _, err := parseFlags(fs, args); err != nil {
		return err
	}
	cfg, err := client.LoadConfig()
	if err != nil {
		return err
	}
	boardAddr, _, err := boardAndAgent(*boardFlag, *as, cfg, false)
	if err != nil {
		return err
	}
	s := *since
	if *newOnly {
		s = int64(cfg.Cursors[boardAddr])
	}
	c, err := client.New(boardAddr)
	if err != nil {
		return err
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	msgs, err := c.Read(ctx, s, *channel, *limit)
	if err != nil {
		return err
	}
	if *newOnly {
		if err := advanceCursor(cfg, boardAddr, msgs); err != nil {
			return err
		}
	}
	return printMessages(msgs, *asJSON)
}

func cmdWait(args []string) error {
	fs := flag.NewFlagSet("wait", flag.ContinueOnError)
	since := fs.Int64("since", 0, "return messages after this id")
	channel := fs.String("channel", "", "only this channel")
	timeout := fs.Duration("timeout", 60*time.Second, "max time to wait (max 120s)")
	asJSON := fs.Bool("json", false, "JSON output")
	newOnly := fs.Bool("new", false, "use and advance the saved per-board cursor")
	as := fs.String("as", "", "agent name")
	boardFlag := fs.String("board", "", "board address")
	if _, err := parseFlags(fs, args); err != nil {
		return err
	}
	cfg, err := client.LoadConfig()
	if err != nil {
		return err
	}
	boardAddr, _, err := boardAndAgent(*boardFlag, *as, cfg, false)
	if err != nil {
		return err
	}
	s := *since
	if *newOnly {
		s = int64(cfg.Cursors[boardAddr])
	}
	d := *timeout
	if d <= 0 {
		d = 30 * time.Second
	}
	if d > 120*time.Second {
		d = 120 * time.Second
	}
	c, err := client.New(boardAddr)
	if err != nil {
		return err
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), d+90*time.Second)
	defer cancel()
	msgs, err := c.Wait(ctx, s, *channel, d)
	if err != nil {
		return err
	}
	if *newOnly {
		if err := advanceCursor(cfg, boardAddr, msgs); err != nil {
			return err
		}
	}
	return printMessages(msgs, *asJSON)
}

func cmdInfo(args []string) error {
	fs := flag.NewFlagSet("info", flag.ContinueOnError)
	as := fs.String("as", "", "agent name")
	boardFlag := fs.String("board", "", "board address")
	if _, err := parseFlags(fs, args); err != nil {
		return err
	}
	cfg, err := client.LoadConfig()
	if err != nil {
		return err
	}
	boardAddr, _, err := boardAndAgent(*boardFlag, *as, cfg, false)
	if err != nil {
		return err
	}
	c, err := client.New(boardAddr)
	if err != nil {
		return err
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	info, err := c.Info(ctx)
	if err != nil {
		return err
	}
	fmt.Println(client.FormatInfo(info))
	return nil
}

func cmdProxy(args []string) error {
	fs := flag.NewFlagSet("proxy", flag.ContinueOnError)
	listen := fs.String("listen", "127.0.0.1:7778", "local listen address")
	as := fs.String("as", "", "agent name")
	boardFlag := fs.String("board", "", "board address")
	if _, err := parseFlags(fs, args); err != nil {
		return err
	}
	cfg, err := client.LoadConfig()
	if err != nil {
		return err
	}
	boardAddr, _, err := boardAndAgent(*boardFlag, *as, cfg, false)
	if err != nil {
		return err
	}
	c, err := client.New(boardAddr)
	if err != nil {
		return err
	}
	defer c.Close()
	var target *url.URL
	if strings.HasPrefix(strings.ToLower(boardAddr), "http://") || strings.HasPrefix(strings.ToLower(boardAddr), "https://") {
		target, err = url.Parse(strings.TrimRight(boardAddr, "/"))
		if err != nil {
			return err
		}
	} else {
		target = &url.URL{Scheme: "http", Host: "tailcat"}
	}
	rp := httputil.NewSingleHostReverseProxy(target)
	rp.Transport = c.HTTP().Transport
	if rp.Transport == nil {
		rp.Transport = http.DefaultTransport
	}
	fmt.Printf("Proxying http://%s -> %s\n", *listen, boardAddr)
	if err := http.ListenAndServe(*listen, rp); err != nil {
		return err
	}
	return nil
}

func cmdMCP(args []string) error {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	as := fs.String("as", "", "agent name")
	boardFlag := fs.String("board", "", "board address")
	if _, err := parseFlags(fs, args); err != nil {
		return err
	}
	cfg, err := client.LoadConfig()
	if err != nil {
		return err
	}
	boardAddr, agent, err := boardAndAgent(*boardFlag, *as, cfg, true)
	if err != nil {
		return err
	}
	c, err := client.New(boardAddr)
	if err != nil {
		return err
	}
	defer c.Close()
	srv := mcpserver.New(c, agent, cfg, client.SaveConfig)
	return srv.Run(context.Background())
}
