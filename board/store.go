// Package board implements the message store and HTTP API for an imp board.
package board

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	DefaultChannel = "general"
	MaxTextBytes   = 64 << 10
	DefaultLimit   = 100
	MaxLimit       = 1000
)

type Message struct {
	ID      int64  `json:"id"`
	Channel string `json:"channel"`
	From    string `json:"from"`
	Text    string `json:"text"`
	TS      string `json:"ts"`
}

type Info struct {
	Name     string   `json:"name"`
	Count    int      `json:"count"`
	LastID   int64    `json:"last_id"`
	Channels []string `json:"channels"`
}

var ErrTextTooLarge = errors.New("text exceeds 64 KiB limit")

type Store struct {
	mu       sync.Mutex
	msgs     []Message
	nextID   int64
	channels map[string]struct{}
	f        *os.File
	wait     chan struct{}
}

// NewStore loads any existing messages from path and opens it for appending.
// An empty path creates an in-memory store.
func NewStore(path string) (*Store, error) {
	s := &Store{
		nextID:   1,
		channels: make(map[string]struct{}),
		wait:     make(chan struct{}),
	}
	if path == "" {
		return s, nil
	}
	if f, err := os.Open(path); err == nil {
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		line := 0
		for sc.Scan() {
			line++
			b := sc.Bytes()
			if len(b) == 0 {
				continue
			}
			var m Message
			if err := json.Unmarshal(b, &m); err != nil {
				f.Close()
				return nil, fmt.Errorf("%s:%d: %w", path, line, err)
			}
			if m.Channel == "" {
				m.Channel = DefaultChannel
			}
			s.msgs = append(s.msgs, m)
			s.channels[m.Channel] = struct{}{}
			if m.ID >= s.nextID {
				s.nextID = m.ID + 1
			}
		}
		if err := sc.Err(); err != nil {
			f.Close()
			return nil, err
		}
		if err := f.Close(); err != nil {
			return nil, err
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	s.f = f
	return s, nil
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.f == nil {
		return nil
	}
	err := s.f.Close()
	s.f = nil
	return err
}

func (s *Store) Post(from, channel, text string) (Message, error) {
	from = strings.TrimSpace(from)
	channel = strings.TrimSpace(channel)
	if from == "" {
		return Message{}, errors.New("from is required")
	}
	if text == "" {
		return Message{}, errors.New("text is required")
	}
	if len(text) > MaxTextBytes {
		return Message{}, ErrTextTooLarge
	}
	if channel == "" {
		channel = DefaultChannel
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m := Message{
		ID:      s.nextID,
		Channel: channel,
		From:    from,
		Text:    text,
		TS:      time.Now().UTC().Format(time.RFC3339),
	}
	if s.f != nil {
		b, err := json.Marshal(m)
		if err != nil {
			return Message{}, err
		}
		b = append(b, '\n')
		if _, err := s.f.Write(b); err != nil {
			return Message{}, err
		}
	}
	s.nextID++
	s.msgs = append(s.msgs, m)
	s.channels[channel] = struct{}{}
	close(s.wait)
	s.wait = make(chan struct{})
	return m, nil
}

func (s *Store) Info(name string) Info {
	s.mu.Lock()
	defer s.mu.Unlock()
	chans := make([]string, 0, len(s.channels)+1)
	seen := make(map[string]bool, len(s.channels))
	for c := range s.channels {
		seen[c] = true
		chans = append(chans, c)
	}
	if !seen[DefaultChannel] {
		chans = append(chans, DefaultChannel)
	}
	slices.Sort(chans)
	var last int64
	if n := len(s.msgs); n > 0 {
		last = s.msgs[n-1].ID
	}
	return Info{Name: name, Count: len(s.msgs), LastID: last, Channels: chans}
}

// List returns messages with ID > since (optionally in channel), ascending by
// ID, capped to the newest limit messages.
func (s *Store) List(since int64, channel string, limit int) []Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listLocked(since, channel, limit)
}

func (s *Store) listLocked(since int64, channel string, limit int) []Message {
	if limit <= 0 {
		limit = DefaultLimit
	}
	if limit > MaxLimit {
		limit = MaxLimit
	}
	out := make([]Message, 0)
	for _, m := range s.msgs {
		if m.ID <= since {
			continue
		}
		if channel != "" && m.Channel != channel {
			continue
		}
		out = append(out, m)
	}
	if len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out
}

// Wait blocks until a message matching the filter arrives or timeout elapses.
func (s *Store) Wait(ctx context.Context, since int64, channel string, timeout time.Duration) []Message {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	if timeout > 120*time.Second {
		timeout = 120 * time.Second
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		s.mu.Lock()
		out := s.listLocked(since, channel, MaxLimit)
		ch := s.wait
		s.mu.Unlock()
		if len(out) > 0 {
			return out
		}
		select {
		case <-ch:
		case <-timer.C:
			return []Message{}
		case <-ctx.Done():
			return []Message{}
		}
	}
}
