package qwenwork

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
)

type contractCase struct {
	ID, Plane, Resource, Method, Route, Idempotency string
	Path, Query, Headers                            map[string]any
	Body, Response                                  any
	Status                                          int
	Stream, Managed                                 bool
}

func TestEveryGeneratedOperation(t *testing.T) {
	b, e := os.ReadFile("tests/cases.json")
	if e != nil {
		t.Fatal(e)
	}
	var cases []contractCase
	if e = json.Unmarshal(b, &cases); e != nil {
		t.Fatal(e)
	}
	var current contractCase
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		expected := current.Route
		for k, v := range current.Path {
			expected = strings.ReplaceAll(expected, "{"+k+"}", url.PathEscape(v.(string)))
		}
		if r.Method != current.Method || r.URL.EscapedPath() != expected {
			t.Errorf("%s: got %s %s want %s %s", current.ID, r.Method, r.URL.EscapedPath(), current.Method, expected)
		}
		io.Copy(io.Discard, r.Body)
		if current.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			if current.Managed {
				io.WriteString(w, "event: agent.message\ndata: {}\n\n")
			} else {
				io.WriteString(w, "event: done\ndata: {}\n\n")
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(current.Status)
		json.NewEncoder(w).Encode(current.Response)
	}))
	defer server.Close()
	admin, _ := NewAdmin(Config{BaseURL: server.URL}, "key")
	app, _ := NewApp(Config{BaseURL: server.URL}, "token")
	for _, test := range cases {
		t.Run(test.ID, func(t *testing.T) {
			current = test
			var target reflect.Value
			if test.Plane == "admin" {
				target = reflect.ValueOf(admin.AdminResource)
			} else {
				target = reflect.ValueOf(app.AppResource)
			}
			parts := strings.Split(test.Resource, ".")
			for _, part := range parts[:len(parts)-1] {
				target = target.Elem().FieldByName(strings.ToUpper(part[:1]) + part[1:])
			}
			last := parts[len(parts)-1]
			method := target.MethodByName(strings.ToUpper(last[:1]) + last[1:])
			if !method.IsValid() {
				t.Fatal("missing generated method")
			}
			request := reflect.New(method.Type().In(1)).Elem()
			request.FieldByName("Input").Set(reflect.ValueOf(Input{Path: test.Path, Query: test.Query, Headers: test.Headers, Body: test.Body}))
			opts := []RequestOption{WithMaxRetries(0)}
			if test.Idempotency == "required" {
				opts = append(opts, WithIdempotencyKey("test-key"))
			}
			result := method.CallSlice([]reflect.Value{reflect.ValueOf(context.Background()), request, reflect.ValueOf(opts)})
			if !result[1].IsNil() {
				t.Fatal(result[1].Interface())
			}
			if test.Stream {
				stream := result[0].Interface().(*EventStream)
				defer stream.Close()
				for {
					_, err := stream.Next()
					if err == io.EOF {
						break
					}
					if err != nil {
						t.Fatal(err)
					}
				}
			}
		})
	}
}
func TestCompletedUpload(t *testing.T) {
	n := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		w.Header().Set("Content-Type", "application/json")
		if n == 1 {
			if r.Header.Get("Idempotency-Key") != "upload-1" {
				t.Error("missing key")
			}
			io.WriteString(w, `{"session_id":"s1","upload_mode":"single","status":"completed"}`)
		} else {
			if r.Header.Get("Idempotency-Key") != "" {
				t.Error("unexpected key")
			}
			io.WriteString(w, `{"file":{"id":"f1"}}`)
		}
	}))
	defer s.Close()
	c, _ := NewApp(Config{BaseURL: s.URL}, "token")
	v, e := c.Drive.UploadFile(context.Background(), []byte("hello"), "/hello.txt", "text/plain", WithIdempotencyKey("upload-1"))
	if e != nil || at(v, "id") != "f1" {
		t.Fatal(e, v)
	}
}
