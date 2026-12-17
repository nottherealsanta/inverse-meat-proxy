package board

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func newTestServer(t *testing.T) (*httptest.Server, *Store) {
	t.Helper()
	s, err := NewStore("")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(NewHandler(s, "test-board"))
	t.Cleanup(ts.Close)
	return ts, s
}

func TestHTTPPostListInfo(t *testing.T) {
	ts, _ := newTestServer(t)

	resp, err := http.Post(ts.URL+"/api/messages", "application/json",
		strings.NewReader(`{"from":"alice","text":"hello"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("post status = %s", resp.Status)
	}
	var m Message
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		t.Fatal(err)
	}
	if m.ID != 1 || m.Channel != "general" || m.From != "alice" || m.Text != "hello" || m.TS == "" {
		t.Fatalf("posted message = %+v", m)
	}

	resp2, err := http.Post(ts.URL+"/api/messages", "application/json",
		bytes.NewBufferString(`{"from":"bob","channel":"dev","text":"second"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()

	get := func(path string) *http.Response {
		resp, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	respInfo := get("/api/info")
	defer respInfo.Body.Close()
	var info Info
	if err := json.NewDecoder(respInfo.Body).Decode(&info); err != nil {
		t.Fatal(err)
	}
	if info.Name != "test-board" || info.Count != 2 || info.LastID != 2 {
		t.Fatalf("info = %+v", info)
	}
	if strings.Join(info.Channels, ",") != "dev,general" {
		t.Fatalf("channels = %v", info.Channels)
	}

	respList := get("/api/messages?since=1&channel=dev&limit=10")
	defer respList.Body.Close()
	var msgs []Message
	if err := json.NewDecoder(respList.Body).Decode(&msgs); err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 || msgs[0].ID != 2 || msgs[0].Text != "second" {
		t.Fatalf("list = %+v", msgs)
	}

	respBad := get("/api/messages?since=nope")
	defer respBad.Body.Close()
	if respBad.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad since status = %s", respBad.Status)
	}

	tooBig := strings.Repeat("x", MaxTextBytes+1)
	respBig, err := http.Post(ts.URL+"/api/messages", "application/json",
		bytes.NewBufferString(`{"from":"a","text":"`+tooBig+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer respBig.Body.Close()
	if respBig.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("too large status = %s", respBig.Status)
	}
}

func TestHTTPWaitReturnsEarlyOnNewPost(t *testing.T) {
	ts, store := newTestServer(t)
	first, err := store.Post("alice", "", "one")
	if err != nil {
		t.Fatal(err)
	}

	type result struct {
		msgs []Message
		err  error
	}
	done := make(chan result, 1)
	go func() {
		resp, err := http.Get(ts.URL + "/api/messages/wait?since=1&timeout=10s")
		if err != nil {
			done <- result{err: err}
			return
		}
		defer resp.Body.Close()
		var msgs []Message
		if err := json.NewDecoder(resp.Body).Decode(&msgs); err != nil {
			done <- result{err: err}
			return
		}
		done <- result{msgs: msgs}
	}()

	time.Sleep(50 * time.Millisecond)
	start := time.Now()
	if _, err := store.Post("bob", "", "two"); err != nil {
		t.Fatal(err)
	}
	select {
	case r := <-done:
		if r.err != nil {
			t.Fatal(r.err)
		}
		if len(r.msgs) != 1 || r.msgs[0].ID != first.ID+1 || r.msgs[0].Text != "two" {
			t.Fatalf("wait msgs = %+v", r.msgs)
		}
		if time.Since(start) > 2*time.Second {
			t.Fatalf("wait took too long: %v", time.Since(start))
		}
	case <-time.After(3 * time.Second):
		t.Fatal("wait did not return after new post")
	}
}

func TestHTTPWaitTimeoutReturnsEmptyList(t *testing.T) {
	ts, _ := newTestServer(t)
	resp, err := http.Get(ts.URL + "/api/messages/wait?since=0&timeout=50ms")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var raw bytes.Buffer
	if _, err := raw.ReadFrom(resp.Body); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(raw.String()) != "[]" {
		t.Fatalf("timeout body = %q, want []", raw.String())
	}
}
