package qwenwork

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

type UploadError struct {
	Stage, SessionID string
	Cause            error
}

func (e *UploadError) Error() string { return "upload failed during " + e.Stage }
func (e *UploadError) Unwrap() error { return e.Cause }
func (r *AppDriveResource) UploadFile(ctx context.Context, data []byte, path, mimeType string, opts ...RequestOption) (result any, err error) {
	c := r.client
	o := Options{Timeout: c.config.Timeout}
	for _, f := range opts {
		f(&o)
	}
	if !validHeader(o.IdempotencyKey) || path == "" {
		return nil, errors.New("path and idempotency key required")
	}
	ctx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()
	stage, sid := "create", ""
	defer func() {
		if err != nil {
			err = &UploadError{stage, sid, err}
		}
	}()
	created, e := c.Call(ctx, "appCreateDriveDirectUpload", Input{Body: map[string]any{"path": path, "size": len(data), "mime_type": mimeType, "upload_mode": "single"}}, opts...)
	if e != nil {
		return nil, e
	}
	m, ok := created.Data.(map[string]any)
	if !ok {
		return nil, errors.New("invalid upload session")
	}
	sid, _ = m["session_id"].(string)
	if sid == "" || m["upload_mode"] != "single" || (m["status"] != "pending" && m["status"] != "completed") {
		return nil, errors.New("invalid upload session")
	}
	if m["status"] != "completed" {
		stage = "upload"
		up, ok := m["upload"].(map[string]any)
		if !ok {
			return nil, errors.New("missing upload URL")
		}
		u, e := url.Parse(fmt.Sprint(up["url"]))
		if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Fragment != "" {
			return nil, errors.New("invalid signed upload URL")
		}
		req, e := http.NewRequestWithContext(ctx, "PUT", u.String(), bytes.NewReader(data))
		if e != nil {
			return nil, e
		}
		if hs, ok := up["headers"].(map[string]any); ok {
			for k, v := range hs {
				switch strings.ToLower(k) {
				case "authorization", "cookie", "proxy-authorization", "x-qwenwork-csrf", "x-request-id", "idempotency-key":
					return nil, errors.New("unexpected business header in upload")
				}
				req.Header.Set(k, fmt.Sprint(v))
			}
		}
		resp, e := c.http.Do(req)
		if e != nil {
			return nil, e
		}
		resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, errors.New("object upload failed")
		}
	}
	stage = "complete"
	completionOptions := []RequestOption{WithRequestID(o.RequestID)}
	if o.MaxRetries != nil {
		completionOptions = append(completionOptions, WithMaxRetries(*o.MaxRetries))
	}
	done, e := c.Call(ctx, "appCompleteDriveDirectUpload", Input{Path: map[string]any{"session_id": sid}}, completionOptions...)
	if e != nil {
		return nil, e
	}
	v := at(done.Data, "file")
	if v == nil {
		return nil, errors.New("missing registered file")
	}
	return v, nil
}
