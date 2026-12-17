package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/nottherealsanta/inverse-meat-proxy/board"
	"github.com/tailscale/tailcat"
	"tailscale.com/types/logger"
)

// Client talks to a board over plain HTTP or over a tailcat tunnel.
type Client struct {
	Board     string
	baseURL   string
	http      *http.Client
	tailcat   *tailcat.Client
	plainHTTP bool
}

func New(boardAddr string) (*Client, error) {
	addr := strings.TrimSpace(boardAddr)
	if addr == "" {
		return nil, errors.New("empty board address")
	}
	lower := strings.ToLower(addr)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		u, err := url.Parse(addr)
		if err != nil || u.Host == "" {
			return nil, fmt.Errorf("invalid board URL %q", boardAddr)
		}
		return &Client{
			Board:     addr,
			baseURL:   strings.TrimRight(addr, "/"),
			http:      &http.Client{},
			plainHTTP: true,
		}, nil
	}
	if _, err := tailcat.ParseAddr(tailcat.Addr(addr)); err != nil {
		return nil, fmt.Errorf("invalid board address %q: expected tc... tailcat address or http URL", boardAddr)
	}
	tc := tailcat.NewClient(tailcat.Addr(addr))
	tc.Logf = logger.Discard
	tr := &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return tc.DialTCPPort(ctx, 80)
		},
		DisableCompression: true,
	}
	return &Client{
		Board:   addr,
		baseURL: "http://tailcat",
		http:    &http.Client{Transport: tr},
		tailcat: tc,
	}, nil
}

func (c *Client) Close() error {
	if c.http != nil {
		c.http.CloseIdleConnections()
	}
	if c.tailcat != nil {
		return c.tailcat.Close()
	}
	return nil
}

// HTTP exposes the underlying HTTP client, e.g. for a reverse proxy transport.
func (c *Client) HTTP() *http.Client { return c.http }

func (c *Client) Info(ctx context.Context) (board.Info, error) {
	var info board.Info
	err := c.do(ctx, http.MethodGet, "/api/info", nil, &info)
	return info, err
}

func (c *Client) Post(ctx context.Context, from, channel, text string) (board.Message, error) {
	req := map[string]string{"from": from, "channel": channel, "text": text}
	var m board.Message
	err := c.do(ctx, http.MethodPost, "/api/messages", req, &m)
	return m, err
}

func (c *Client) Read(ctx context.Context, since int64, channel string, limit int) ([]board.Message, error) {
	q := url.Values{}
	if since > 0 {
		q.Set("since", strconv.FormatInt(since, 10))
	}
	if channel != "" {
		q.Set("channel", channel)
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	var msgs []board.Message
	err := c.do(ctx, http.MethodGet, "/api/messages?"+q.Encode(), nil, &msgs)
	if msgs == nil {
		msgs = []board.Message{}
	}
	return msgs, err
}

func (c *Client) Wait(ctx context.Context, since int64, channel string, timeout time.Duration) ([]board.Message, error) {
	q := url.Values{}
	if since > 0 {
		q.Set("since", strconv.FormatInt(since, 10))
	}
	if channel != "" {
		q.Set("channel", channel)
	}
	if timeout > 0 {
		q.Set("timeout", timeout.String())
	}
	var msgs []board.Message
	err := c.do(ctx, http.MethodGet, "/api/messages/wait?"+q.Encode(), nil, &msgs)
	if msgs == nil {
		msgs = []board.Message{}
	}
	return msgs, err
}

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(b, &e) == nil && e.Error != "" {
			return fmt.Errorf("board error (%s): %s", resp.Status, e.Error)
		}
		msg := strings.TrimSpace(string(b))
		if msg == "" {
			msg = resp.Status
		}
		return fmt.Errorf("board error: %s", msg)
	}
	if out == nil {
		io.Copy(io.Discard, resp.Body)
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}
