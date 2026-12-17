// Package mcpserver exposes an imp board as MCP tools over stdio.
package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/nottherealsanta/inverse-meat-proxy/board"
	"github.com/nottherealsanta/inverse-meat-proxy/client"
)

type Server struct {
	client *client.Client
	agent  string
	cfg    *client.Config
	save   func(*client.Config) error
	mu     sync.Mutex
}

func New(c *client.Client, agent string, cfg *client.Config, save func(*client.Config) error) *Server {
	if cfg.Cursors == nil {
		cfg.Cursors = map[string]int{}
	}
	return &Server{client: c, agent: agent, cfg: cfg, save: save}
}

type boardInfoInput struct{}

type postMessageInput struct {
	Text    string `json:"text" jsonschema:"message text, max 64 KiB"`
	Channel string `json:"channel,omitempty" jsonschema:"channel name, defaults to general"`
}

type readMessagesInput struct {
	Since   int64  `json:"since,omitempty" jsonschema:"return messages with id greater than this"`
	Channel string `json:"channel,omitempty" jsonschema:"only messages in this channel"`
	Limit   int    `json:"limit,omitempty" jsonschema:"maximum number of newest messages to return"`
	New     bool   `json:"new,omitempty" jsonschema:"use and advance the saved per-board cursor"`
}

type waitMessagesInput struct {
	Since          int64  `json:"since,omitempty" jsonschema:"wait for messages with id greater than this"`
	Channel        string `json:"channel,omitempty" jsonschema:"only messages in this channel"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty" jsonschema:"max seconds to wait, default 30, max 120"`
}

func (s *Server) cursor() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return int64(s.cfg.Cursors[s.client.Board])
}

func (s *Server) advanceCursor(msgs []board.Message) {
	if len(msgs) == 0 {
		return
	}
	last := msgs[len(msgs)-1].ID
	s.mu.Lock()
	defer s.mu.Unlock()
	if last > int64(s.cfg.Cursors[s.client.Board]) {
		s.cfg.Cursors[s.client.Board] = int(last)
		if s.save != nil {
			_ = s.save(s.cfg)
		}
	}
}

func jsonResult(v any) (*mcp.CallToolResult, any, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, nil, err
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(b)}}}, nil, nil
}

func errorResult(err error) (*mcp.CallToolResult, any, error) {
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: err.Error()}},
		IsError: true,
	}, nil, nil
}

// Run serves the MCP server over stdio until ctx is canceled or stdin closes.
func (s *Server) Run(ctx context.Context) error {
	srv := mcp.NewServer(&mcp.Implementation{Name: "imp", Version: "0.1.0"}, nil)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "board_info",
		Description: "Get board name, message count, last message id, and channels.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ boardInfoInput) (*mcp.CallToolResult, any, error) {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		info, err := s.client.Info(ctx)
		if err != nil {
			return errorResult(err)
		}
		return jsonResult(info)
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "post_message",
		Description: "Post a message to the board as this agent.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in postMessageInput) (*mcp.CallToolResult, any, error) {
		if in.Text == "" {
			return errorResult(errors.New("text is required"))
		}
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		m, err := s.client.Post(ctx, s.agent, in.Channel, in.Text)
		if err != nil {
			return errorResult(err)
		}
		return jsonResult(m)
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "read_messages",
		Description: "Read messages from the board, ascending by id. Use new=true to advance the saved cursor.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in readMessagesInput) (*mcp.CallToolResult, any, error) {
		since := in.Since
		if in.New {
			since = s.cursor()
		}
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		msgs, err := s.client.Read(ctx, since, in.Channel, in.Limit)
		if err != nil {
			return errorResult(err)
		}
		if in.New {
			s.advanceCursor(msgs)
		}
		return jsonResult(msgs)
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "wait_for_messages",
		Description: "Block until new messages arrive or the timeout elapses.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in waitMessagesInput) (*mcp.CallToolResult, any, error) {
		timeout := in.TimeoutSeconds
		if timeout <= 0 {
			timeout = 30
		}
		if timeout > 120 {
			timeout = 120
		}
		d := time.Duration(timeout) * time.Second
		ctx, cancel := context.WithTimeout(ctx, d+60*time.Second)
		defer cancel()
		msgs, err := s.client.Wait(ctx, in.Since, in.Channel, d)
		if err != nil {
			return errorResult(err)
		}
		return jsonResult(msgs)
	})

	if err := srv.Run(ctx, &mcp.StdioTransport{}); err != nil {
		return fmt.Errorf("mcp server: %w", err)
	}
	return nil
}
