package qwenwork

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSurface(t *testing.T) {
	if len(operations) != 341 {
		t.Fatal(len(operations))
	}
	for _, op := range operations {
		if op.Path == "" || op.Plane == "" {
			t.Fatal(op)
		}
	}
}
func TestRetryAndAuth(t *testing.T) {
	count := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count++
		if r.Header.Get("Authorization") != "Bearer key" {
			t.Error("missing auth")
		}
		w.Header().Set("Content-Type", "application/json")
		if count == 1 {
			w.WriteHeader(503)
			io.WriteString(w, `{"error":{"type":"busy"}}`)
		} else {
			io.WriteString(w, `{"items":[],"total":0}`)
		}
	}))
	defer s.Close()
	c, e := NewAdmin(Config{BaseURL: s.URL}, "key")
	if e != nil {
		t.Fatal(e)
	}
	_, e = c.Users.List(context.Background(), AdminUsersListRequest{})
	if e != nil || count != 2 {
		t.Fatal(e, count)
	}
}
func TestWriteNoRetry(t *testing.T) {
	count := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count++
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("request-id", "r1")
		w.WriteHeader(503)
		io.WriteString(w, `{"error":{"type":"busy"}}`)
	}))
	defer s.Close()
	c, _ := NewApp(Config{BaseURL: s.URL}, "token")
	_, e := c.Sessions.Create(context.Background(), AppSessionsCreateRequest{Input: Input{Body: map[string]any{}}})
	var api *APIError
	if !errors.As(e, &api) || api.Code != "busy" || api.RequestID != "r1" || count != 1 {
		t.Fatal(e, count)
	}
}
func TestManagedPathAndNull(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.RequestURI, "a%2Fb") {
			t.Error(r.RequestURI)
		}
		if r.Header.Get("anthropic-version") != "2026-10-21" {
			t.Error(r.Header)
		}
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		if v, ok := body["metadata"]; !ok || v != nil {
			t.Error(body)
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{}`)
	}))
	defer s.Close()
	c, _ := NewApp(Config{BaseURL: s.URL}, "token")
	op := operations["appClaudeUpdateSession"]
	p := map[string]any{}
	for _, k := range op.PathParams {
		p[k] = "a/b"
	}
	_, e := c.client.Call(context.Background(), op.OperationID, Input{Path: p, Body: map[string]any{"metadata": nil}})
	if e != nil {
		t.Fatal(e)
	}
}
func TestStream(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "id: checkpoint\r\n\r\nevent: agent.message\r\ndata: {}\r\n\r\n")
	}))
	defer s.Close()
	c, _ := NewApp(Config{BaseURL: s.URL}, "token")
	var op Operation
	for _, o := range operations {
		if o.StreamProtocol == "managed" {
			op = o
			break
		}
	}
	p := map[string]any{}
	for _, k := range op.PathParams {
		p[k] = "id"
	}
	stream, e := c.client.Stream(context.Background(), op.OperationID, Input{Path: p})
	if e != nil {
		t.Fatal(e)
	}
	defer stream.Close()
	event, e := stream.Next()
	if e != nil || event.Event != "agent.message" || stream.LastEventID != "checkpoint" {
		t.Fatal(e, event)
	}
	_, e = stream.Next()
	if e != io.EOF {
		t.Fatal(e)
	}
}
func TestCancellation(t *testing.T) {
	c, _ := NewAdmin(Config{BaseURL: "http://127.0.0.1:1"}, "key")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, e := c.Users.List(ctx, AdminUsersListRequest{})
	if !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
}
