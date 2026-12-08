package qwenwork

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMultipartModelAndRepeatedFiles(t *testing.T) {
	type model map[string]any
	encoded, contentType, err := encodeMultipart(model{"files": []FilePart{{Content: []byte("a"), Filename: "a.txt"}, {Content: []byte("b"), Filename: "b.txt"}}, "metadata": map[string]any{"enabled": true}})
	if err != nil {
		t.Fatal(err)
	}
	_, params, _ := mime.ParseMediaType(contentType)
	reader := multipart.NewReader(bytes.NewReader(encoded), params["boundary"])
	got := map[string][]string{}
	for {
		part, e := reader.NextPart()
		if e == io.EOF {
			break
		}
		if e != nil {
			t.Fatal(e)
		}
		b, _ := io.ReadAll(part)
		got[part.FormName()] = append(got[part.FormName()], string(b))
	}
	if strings.Join(got["files"], "") != "ab" || got["metadata"][0] != `{"enabled":true}` {
		t.Fatal(got)
	}
	if _, _, e := encodeMultipart("invalid"); e == nil {
		t.Fatal("expected map validation")
	}
	if _, _, e := encodeMultipart(model{"file": FilePart{ContentType: "text/plain\r\nx-evil: 1"}}); e == nil {
		t.Fatal("expected header validation")
	}
}

func TestResponseNumberPrecision(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"items":[],"total":9007199254740993}`)
	}))
	defer s.Close()
	c, _ := NewAdmin(Config{BaseURL: s.URL}, "key")
	result, err := c.Users.List(context.Background(), AdminUsersListRequest{})
	if err != nil {
		t.Fatal(err)
	}
	data, err := Decode[map[string]json.RawMessage](result.Data)
	if err != nil || string(data["total"]) != "9007199254740993" {
		t.Fatal(data, err)
	}
}

func TestBodyDeadline(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer s.Close()
	c, _ := NewAdmin(Config{BaseURL: s.URL}, "key")
	_, err := c.Users.List(context.Background(), AdminUsersListRequest{}, WithTimeout(50*time.Millisecond))
	if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}

func TestFullDirectUpload(t *testing.T) {
	var base string
	stages := []string{}
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/signed" {
			stages = append(stages, "put")
			if r.Method != "PUT" || r.Header.Get("Authorization") != "" || r.Header.Get("Idempotency-Key") != "" {
				t.Error(r.Method, r.Header)
			}
			b, _ := io.ReadAll(r.Body)
			if string(b) != "hello" {
				t.Error(string(b))
			}
			w.WriteHeader(204)
		} else if strings.HasSuffix(r.URL.Path, "/complete") {
			stages = append(stages, "complete")
			if r.Header.Get("Authorization") != "Bearer token" || r.Header.Get("Idempotency-Key") != "" {
				t.Error(r.Header)
			}
			io.WriteString(w, `{"file":{"id":"f1"}}`)
		} else {
			stages = append(stages, "create")
			if r.Header.Get("Idempotency-Key") != "upload-1" {
				t.Error(r.Header)
			}
			json.NewEncoder(w).Encode(map[string]any{"session_id": "s1", "upload_mode": "single", "status": "pending", "upload": map[string]any{"url": base + "/signed", "headers": map[string]string{"content-type": "text/plain"}}})
		}
	}))
	defer s.Close()
	base = s.URL
	c, err := NewApp(Config{BaseURL: base, HTTPClient: s.Client()}, "token")
	if err != nil {
		t.Fatal(err)
	}
	file, err := c.Drive.UploadFile(context.Background(), []byte("hello"), "/hello.txt", "text/plain", WithIdempotencyKey("upload-1"))
	if err != nil || at(file, "id") != "f1" || strings.Join(stages, ",") != "create,put,complete" {
		t.Fatal(file, err, stages)
	}
}

func TestUploadCompletionRespectsRetryOverride(t *testing.T) {
	n := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		w.Header().Set("Content-Type", "application/json")
		if n == 1 {
			io.WriteString(w, `{"session_id":"s1","upload_mode":"single","status":"completed"}`)
		} else {
			w.WriteHeader(503)
			io.WriteString(w, `{}`)
		}
	}))
	defer s.Close()
	c, _ := NewApp(Config{BaseURL: s.URL}, "token")
	_, err := c.Drive.UploadFile(context.Background(), []byte("hello"), "/hello.txt", "text/plain", WithIdempotencyKey("key"), WithMaxRetries(0))
	var upload *UploadError
	if !errors.As(err, &upload) || upload.Stage != "complete" || n != 2 {
		t.Fatal(err, n)
	}
}
