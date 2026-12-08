package qwenwork

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

type Event struct {
	Kind, Event, RawData, ID string
	Data                     any
	Retry                    *int64
}
type EventStream struct {
	response    *http.Response
	cancel      context.CancelFunc
	scanner     *bufio.Scanner
	managed     bool
	done        bool
	LastEventID string
	timer       *time.Timer
	mu          sync.Mutex
	closed      bool
	err         error
}
type heartbeatReader struct {
	io.Reader
	s    *EventStream
	idle time.Duration
}

func (r heartbeatReader) Read(p []byte) (int, error) {
	n, e := r.Reader.Read(p)
	r.s.mu.Lock()
	if !r.s.closed {
		r.s.timer.Reset(r.idle)
	}
	r.s.mu.Unlock()
	return n, e
}
func splitLine(b []byte, eof bool) (int, []byte, error) {
	for i, c := range b {
		if c == '\n' {
			return i + 1, b[:i], nil
		}
		if c == '\r' {
			if i+1 == len(b) && !eof {
				return 0, nil, nil
			}
			n := 1
			if i+1 < len(b) && b[i+1] == '\n' {
				n = 2
			}
			return i + n, b[:i], nil
		}
	}
	if eof && len(b) > 0 {
		return 0, nil, errors.New("incomplete SSE line")
	}
	return 0, nil, nil
}
func (c *Client) Stream(ctx context.Context, id string, in Input, opts ...RequestOption) (*EventStream, error) {
	r, cancel, op, o, e := c.send(ctx, id, in, opts...)
	if e != nil {
		return nil, e
	}
	if !strings.HasPrefix(strings.ToLower(r.Header.Get("content-type")), "text/event-stream") {
		r.Body.Close()
		cancel()
		return nil, errors.New("expected event stream")
	}
	s := &EventStream{response: r, cancel: cancel, managed: op.StreamProtocol == "managed", LastEventID: o.LastEventID}
	if s.managed {
		if page, ok := in.Query["page"].(string); ok {
			s.LastEventID = page
		}
	}
	s.timer = time.AfterFunc(o.IdleTimeout, func() { s.mu.Lock(); s.err = errors.New("event stream idle timeout"); s.mu.Unlock(); s.Close() })
	s.scanner = bufio.NewScanner(heartbeatReader{r.Body, s, o.IdleTimeout})
	s.scanner.Buffer(make([]byte, 4096), 8*1024*1024)
	s.scanner.Split(splitLine)
	return s, nil
}
func (s *EventStream) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	s.timer.Stop()
	s.mu.Unlock()
	s.cancel()
	return s.response.Body.Close()
}
func (s *EventStream) Next() (*Event, error) {
	if s.done {
		return nil, io.EOF
	}
	var data []string
	name := ""
	var id *string
	var retry *int64
	known := map[string]bool{"session_event": true, "session_status": true, "content_blocked": true, "done": true, "error": true}
	if s.managed {
		known = map[string]bool{"user.message": true, "user.interrupt": true, "user.custom_tool_result": true, "agent.custom_tool_use": true, "agent.message": true, "agent.thinking": true, "agent.tool_use": true, "agent.tool_result": true, "session.status_idle": true, "session.error": true, "error": true}
	}
	for s.scanner.Scan() {
		line := s.scanner.Text()
		if !utf8.ValidString(line) {
			s.Close()
			return nil, errors.New("invalid SSE UTF-8")
		}
		if line == "" {
			if len(data) == 0 {
				if s.managed && id != nil {
					s.LastEventID = *id
				}
				name = ""
				id = nil
				retry = nil
				continue
			}
			if name == "" {
				name = "message"
			}
			raw := strings.Join(data, "\n")
			var value any
			e := json.Unmarshal([]byte(raw), &value)
			if e != nil {
				if known[name] {
					s.Close()
					return nil, errors.New("invalid known SSE JSON")
				}
				value = raw
			}
			if known[name] {
				if _, ok := value.(map[string]any); !ok {
					s.Close()
					return nil, errors.New("expected SSE object")
				}
			}
			ev := &Event{Kind: "unknown", Event: name, RawData: raw, Data: value, Retry: retry}
			if known[name] {
				ev.Kind = "known"
			}
			if id != nil {
				s.LastEventID = *id
				ev.ID = *id
			}
			if name == "error" {
				s.Close()
				return nil, &APIError{Message: "event subscription failed", Body: value, RequestID: requestID(s.response.Header)}
			}
			if !s.managed && name == "done" {
				s.done = true
				s.Close()
			}
			return ev, nil
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		f, v, _ := strings.Cut(line, ":")
		v = strings.TrimPrefix(v, " ")
		switch f {
		case "event":
			name = v
		case "data":
			data = append(data, v)
		case "id":
			if !strings.ContainsRune(v, 0) {
				id = &v
			}
		case "retry":
			if n, e := strconv.ParseInt(v, 10, 64); e == nil && n >= 0 {
				retry = &n
			}
		}
	}
	s.Close()
	s.done = true
	s.mu.Lock()
	err := s.err
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if e := s.scanner.Err(); e != nil {
		return nil, e
	}
	if !s.managed || len(data) > 0 || name != "" || id != nil {
		return nil, errors.New("SSE ended before complete terminal frame")
	}
	return nil, io.EOF
}
