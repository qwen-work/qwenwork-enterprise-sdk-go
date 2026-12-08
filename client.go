package qwenwork

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"math/rand"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"
)

//go:embed operations.json
var catalog []byte

type Parameter struct {
	Name     string
	Required bool
	Style    string
	Explode  bool
}
type Operation struct {
	OperationID             string `json:"operationId"`
	Plane, Method, Path     string
	PathParams              []string
	Query, Headers          []Parameter
	DefaultHeaders          map[string]string
	BodyRequired            bool
	BodyMedia               string
	Media                   []string
	Idempotency             string
	Retry, Stream, Redirect bool
	StreamProtocol          string
	Pagination              map[string]any
}

var operations map[string]Operation

func init() {
	if err := json.Unmarshal(catalog, &operations); err != nil {
		panic(err)
	}
}

type Input struct {
	Path, Query, Headers map[string]any
	Body                 any
}
type Config struct {
	BaseURL       string
	Timeout       time.Duration
	MaxRetries    *int
	HTTPClient    *http.Client
	TokenProvider func(context.Context) (string, error)
	OnRequest     func(Diagnostic)
}
type Diagnostic struct {
	Operation, Method, Route, RequestID string
	Status, Attempt                     int
	Duration                            time.Duration
}
type Options struct {
	Timeout                                time.Duration
	MaxRetries                             *int
	IdempotencyKey, RequestID, LastEventID string
	IdleTimeout                            time.Duration
}
type RequestOption func(*Options)

func WithTimeout(v time.Duration) RequestOption     { return func(o *Options) { o.Timeout = v } }
func WithMaxRetries(v int) RequestOption            { return func(o *Options) { o.MaxRetries = &v } }
func WithIdempotencyKey(v string) RequestOption     { return func(o *Options) { o.IdempotencyKey = v } }
func WithRequestID(v string) RequestOption          { return func(o *Options) { o.RequestID = v } }
func WithLastEventID(v string) RequestOption        { return func(o *Options) { o.LastEventID = v } }
func WithIdleTimeout(v time.Duration) RequestOption { return func(o *Options) { o.IdleTimeout = v } }

type Client struct {
	base, credential, plane string
	config                  Config
	http                    *http.Client
}
type QwenWorkAdmin struct{ *AdminResource }
type QwenWorkApp struct{ *AppResource }

func NewAdmin(config Config, apiKey string) (*QwenWorkAdmin, error) {
	if config.TokenProvider != nil {
		return nil, errors.New("admin requires api key")
	}
	c, e := newClient(config, apiKey, "admin")
	if e != nil {
		return nil, e
	}
	return &QwenWorkAdmin{newAdminResource(c)}, nil
}
func NewApp(config Config, accessToken string) (*QwenWorkApp, error) {
	c, e := newClient(config, accessToken, "app")
	if e != nil {
		return nil, e
	}
	return &QwenWorkApp{newAppResource(c)}, nil
}
func validHeader(s string) bool { return strings.TrimSpace(s) != "" && !strings.ContainsAny(s, "\r\n") }
func newClient(config Config, credential, plane string) (*Client, error) {
	u, e := url.Parse(config.BaseURL)
	if e != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") || (u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"))) {
		return nil, errors.New("base URL must be an HTTPS origin (HTTP loopback allowed)")
	}
	if (credential == "") == (config.TokenProvider == nil) {
		return nil, errors.New("exactly one credential or token provider required")
	}
	if credential != "" && !validHeader(credential) {
		return nil, errors.New("invalid credential")
	}
	if config.Timeout == 0 {
		config.Timeout = 30 * time.Second
	}
	if config.Timeout < 0 {
		return nil, errors.New("invalid timeout")
	}
	if config.MaxRetries == nil {
		n := 2
		config.MaxRetries = &n
	}
	if *config.MaxRetries < 0 {
		return nil, errors.New("invalid retries")
	}
	client := http.Client{}
	if config.HTTPClient != nil {
		client = *config.HTTPClient
	}
	client.Timeout = 0
	client.Jar = nil
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Client{strings.TrimRight(config.BaseURL, "/"), credential, plane, config, &client}, nil
}

type APIError struct {
	Status    int
	Code      any
	Details   any
	Body      any
	Headers   http.Header
	RequestID string
	Cause     error
	Message   string
}

func (e *APIError) Error() string { return e.Message }
func (e *APIError) Unwrap() error { return e.Cause }

type Response[T any] struct {
	Data      T
	Raw       []byte
	Status    int
	Headers   http.Header
	RequestID string
}

func Decode[T any](value any) (T, error) {
	var v T
	b, e := json.Marshal(value)
	if e == nil {
		e = json.Unmarshal(b, &v)
	}
	return v, e
}
func requestID(h http.Header) string {
	if s := h.Get("x-request-id"); s != "" {
		return s
	}
	return h.Get("request-id")
}
func responseError(r *http.Response, b []byte) *APIError {
	var body any
	if json.Unmarshal(b, &body) != nil {
		body = string(b)
	}
	e := &APIError{Status: r.StatusCode, Headers: r.Header.Clone(), RequestID: requestID(r.Header), Body: body, Message: fmt.Sprintf("API request failed (HTTP %d)", r.StatusCode)}
	if o, ok := body.(map[string]any); ok {
		e.Code = o["code"]
		e.Details = o["details"]
		if e.Details == nil {
			e.Details = o["detail"]
		}
		if e.RequestID == "" {
			e.RequestID, _ = o["request_id"].(string)
		}
		if n, ok := o["error"].(map[string]any); ok {
			if e.Code == nil {
				e.Code = n["code"]
				if e.Code == nil {
					e.Code = n["type"]
				}
			}
			if e.Details == nil {
				e.Details = n["details"]
			}
		}
	}
	return e
}
func scalar(v any) (string, error) {
	if v == nil {
		return "", errors.New("null query value")
	}
	switch v.(type) {
	case map[string]any, []any:
		return "", errors.New("nested query value")
	}
	return fmt.Sprint(v), nil
}
func wireMap(v any) map[string]any {
	b, _ := json.Marshal(v)
	var x map[string]any
	_ = json.Unmarshal(b, &x)
	return x
}
func serialize(base string, op Operation, in Input, o Options) (string, http.Header, []byte, error) {
	route := op.Path
	for _, k := range op.PathParams {
		v, ok := in.Path[k]
		s := fmt.Sprint(v)
		if !ok || v == nil || s == "" || s == "." || s == ".." {
			return "", nil, nil, fmt.Errorf("invalid path parameter %s", k)
		}
		route = strings.ReplaceAll(route, "{"+k+"}", url.PathEscape(s))
	}
	spec := map[string]Parameter{}
	for _, p := range op.Query {
		spec[p.Name] = p
	}
	q := url.Values{}
	for k, value := range in.Query {
		p, ok := spec[k]
		if !ok {
			return "", nil, nil, fmt.Errorf("unknown query %s", k)
		}
		b, e := json.Marshal(value)
		if e != nil {
			return "", nil, nil, e
		}
		var v any
		decoder := json.NewDecoder(bytes.NewReader(b))
		decoder.UseNumber()
		_ = decoder.Decode(&v)
		switch x := v.(type) {
		case []any:
			items := []string{}
			for _, i := range x {
				s, e := scalar(i)
				if e != nil {
					return "", nil, nil, e
				}
				if p.Explode {
					q.Add(k, s)
				} else {
					items = append(items, s)
				}
			}
			if !p.Explode {
				sep := ","
				if p.Style == "spaceDelimited" {
					sep = " "
				}
				if p.Style == "pipeDelimited" {
					sep = "|"
				}
				q.Set(k, strings.Join(items, sep))
			}
		case map[string]any:
			items := []string{}
			keys := make([]string, 0, len(x))
			for a := range x {
				keys = append(keys, a)
			}
			sort.Strings(keys)
			for _, a := range keys {
				b := x[a]
				s, e := scalar(b)
				if e != nil {
					return "", nil, nil, e
				}
				if p.Style == "deepObject" {
					q.Add(k+"["+a+"]", s)
				} else if p.Explode {
					q.Add(a, s)
				} else {
					items = append(items, a, s)
				}
			}
			if p.Style != "deepObject" && !p.Explode {
				q.Set(k, strings.Join(items, ","))
			}
		default:
			s, e := scalar(v)
			if e != nil {
				return "", nil, nil, e
			}
			q.Set(k, s)
		}
	}
	for _, p := range op.Query {
		if _, ok := in.Query[p.Name]; p.Required && !ok {
			return "", nil, nil, fmt.Errorf("missing query %s", p.Name)
		}
	}
	h := http.Header{}
	for k, v := range op.DefaultHeaders {
		h.Set(k, v)
	}
	allowed := map[string]Parameter{}
	for _, p := range op.Headers {
		allowed[strings.ToLower(p.Name)] = p
	}
	for k, v := range in.Headers {
		if _, ok := allowed[strings.ToLower(k)]; !ok {
			return "", nil, nil, fmt.Errorf("unsupported header %s", k)
		}
		if !validHeader(fmt.Sprint(v)) {
			return "", nil, nil, errors.New("invalid header")
		}
		h.Set(k, fmt.Sprint(v))
	}
	for _, p := range op.Headers {
		if p.Required && h.Get(p.Name) == "" {
			return "", nil, nil, fmt.Errorf("missing header %s", p.Name)
		}
	}
	if op.Idempotency == "required" && !validHeader(o.IdempotencyKey) {
		return "", nil, nil, errors.New("idempotency key required")
	}
	if op.Idempotency == "none" && o.IdempotencyKey != "" {
		return "", nil, nil, errors.New("idempotency unsupported")
	}
	if o.IdempotencyKey != "" {
		if !validHeader(o.IdempotencyKey) {
			return "", nil, nil, errors.New("invalid idempotency key")
		}
		h.Set("idempotency-key", o.IdempotencyKey)
	}
	if o.RequestID != "" {
		if !validHeader(o.RequestID) {
			return "", nil, nil, errors.New("invalid request id")
		}
		h.Set("x-request-id", o.RequestID)
	}
	h.Set("accept", strings.Join(op.Media, ", "))
	if h.Get("accept") == "" {
		h.Set("accept", "*/*")
	}
	if op.Stream {
		h.Set("accept", "text/event-stream")
		if o.LastEventID != "" {
			if !validHeader(o.LastEventID) {
				return "", nil, nil, errors.New("invalid checkpoint")
			}
			if op.StreamProtocol != "managed" {
				for _, ch := range o.LastEventID {
					if ch < '0' || ch > '9' {
						return "", nil, nil, errors.New("native checkpoint must be decimal")
					}
				}
				if v, ok := in.Query["cursor"]; ok {
					cursor, valid := new(big.Int).SetString(fmt.Sprint(v), 10)
					checkpoint, _ := new(big.Int).SetString(o.LastEventID, 10)
					if !valid || cursor.Cmp(checkpoint) != 0 {
						return "", nil, nil, errors.New("cursor and checkpoint disagree")
					}
				}
			}
			h.Set("last-event-id", o.LastEventID)
		}
	}
	var body []byte
	var e error
	if op.BodyRequired && in.Body == nil {
		return "", nil, nil, errors.New("request body required")
	}
	if in.Body != nil {
		if strings.Contains(op.BodyMedia, "json") {
			body, e = json.Marshal(in.Body)
			h.Set("content-type", op.BodyMedia)
		} else if op.BodyMedia == "multipart/form-data" {
			var contentType string
			body, contentType, e = encodeMultipart(in.Body)
			h.Set("content-type", contentType)
		} else {
			switch b := in.Body.(type) {
			case []byte:
				body = b
			case string:
				body = []byte(b)
			default:
				return "", nil, nil, errors.New("unsupported body")
			}
			h.Set("content-type", op.BodyMedia)
		}
	}
	if e != nil {
		return "", nil, nil, e
	}
	target := base + route
	if len(q) > 0 {
		target += "?" + q.Encode()
	}
	return target, h, body, nil
}

type FilePart struct {
	Content               []byte
	Filename, ContentType string
}

func encodeMultipart(fields any) ([]byte, string, error) {
	value := reflect.ValueOf(fields)
	if value.Kind() != reflect.Map || value.Type().Key().Kind() != reflect.String {
		return nil, "", errors.New("multipart body must be a string-keyed map")
	}
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	for _, key := range value.MapKeys() {
		name := key.String()
		if strings.ContainsAny(name, "\r\n\"\\") {
			return nil, "", errors.New("invalid multipart name")
		}
		item := value.MapIndex(key).Interface()
		values := []any{item}
		reflected := reflect.ValueOf(item)
		if reflected.IsValid() && (reflected.Kind() == reflect.Slice || reflected.Kind() == reflect.Array) {
			values = nil
			for i := 0; i < reflected.Len(); i++ {
				values = append(values, reflected.Index(i).Interface())
			}
		}
		for _, v := range values {
			if file, ok := v.(FilePart); ok {
				if strings.ContainsAny(file.Filename, "\r\n\"\\") {
					return nil, "", errors.New("invalid multipart filename")
				}
				contentType := file.ContentType
				if contentType == "" {
					contentType = "application/octet-stream"
				}
				if !validHeader(contentType) {
					return nil, "", errors.New("invalid multipart content type")
				}
				header := textproto.MIMEHeader{}
				header.Set("Content-Disposition", fmt.Sprintf("form-data; name=\"%s\"; filename=\"%s\"", name, file.Filename))
				header.Set("Content-Type", contentType)
				part, err := writer.CreatePart(header)
				if err != nil {
					return nil, "", err
				}
				if _, err = part.Write(file.Content); err != nil {
					return nil, "", err
				}
			} else {
				if v == nil {
					return nil, "", errors.New("null multipart value")
				}
				text := fmt.Sprint(v)
				rv := reflect.ValueOf(v)
				if rv.Kind() == reflect.Map || rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array {
					encoded, err := json.Marshal(v)
					if err != nil {
						return nil, "", err
					}
					text = string(encoded)
				}
				if err := writer.WriteField(name, text); err != nil {
					return nil, "", err
				}
			}
		}
	}
	if err := writer.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), writer.FormDataContentType(), nil
}
func (c *Client) send(ctx context.Context, id string, in Input, opts ...RequestOption) (*http.Response, context.CancelFunc, Operation, Options, error) {
	op, ok := operations[id]
	o := Options{Timeout: c.config.Timeout, MaxRetries: c.config.MaxRetries, IdleTimeout: 120 * time.Second}
	for _, f := range opts {
		f(&o)
	}
	fail := func(e error) (*http.Response, context.CancelFunc, Operation, Options, error) {
		return nil, nil, op, o, e
	}
	if !ok || op.Plane != c.plane {
		return fail(errors.New("unknown operation or credential plane mismatch"))
	}
	if o.Timeout <= 0 || o.IdleTimeout <= 0 || o.MaxRetries == nil || *o.MaxRetries < 0 {
		return fail(errors.New("invalid timeout or retries"))
	}
	target, h, body, e := serialize(c.base, op, in, o)
	if e != nil {
		return fail(e)
	}
	life, cancel := context.WithCancel(ctx)
	timer := time.AfterFunc(o.Timeout, cancel)
	end := time.Now().Add(o.Timeout)
	credential := c.credential
	if c.config.TokenProvider != nil {
		credential, e = c.config.TokenProvider(life)
	}
	if e != nil || !validHeader(credential) {
		timer.Stop()
		cancel()
		if e == nil {
			e = errors.New("invalid credential")
		}
		return fail(e)
	}
	h.Set("authorization", "Bearer "+credential)
	canRetry := op.Retry && (op.Idempotency != "optional" || o.IdempotencyKey != "" || op.Method == "GET" || op.Method == "HEAD")
	for attempt := 0; ; attempt++ {
		start := time.Now()
		req, e := http.NewRequestWithContext(life, op.Method, target, bytes.NewReader(body))
		if e != nil {
			timer.Stop()
			cancel()
			return fail(e)
		}
		req.Header = h.Clone()
		r, e := c.http.Do(req)
		if c.config.OnRequest != nil {
			func() {
				defer func() { _ = recover() }()
				d := Diagnostic{Operation: id, Method: op.Method, Route: op.Path, Attempt: attempt + 1, Duration: time.Since(start)}
				if r != nil {
					d.Status = r.StatusCode
					d.RequestID = requestID(r.Header)
				}
				c.config.OnRequest(d)
			}()
		}
		transient := e != nil
		wait := time.Duration(rand.Float64() * float64(min(500*time.Millisecond*time.Duration(1<<min(attempt, 5)), 8*time.Second)))
		if r != nil {
			if (r.StatusCode >= 200 && r.StatusCode < 300) || (op.Redirect && r.StatusCode >= 300 && r.StatusCode < 400) {
				if op.Stream {
					timer.Stop()
				}
				return r, func() { timer.Stop(); cancel() }, op, o, nil
			}
			b, readErr := io.ReadAll(r.Body)
			r.Body.Close()
			if readErr != nil {
				e = readErr
			} else {
				e = responseError(r, b)
			}
			switch r.StatusCode {
			case 408, 429, 502, 503, 504:
				transient = true
			default:
				transient = false
			}
			if s := r.Header.Get("retry-after"); s != "" {
				if v, err := strconv.ParseFloat(s, 64); err == nil {
					wait = max(wait, time.Duration(v*float64(time.Second)))
				} else if d, err := http.ParseTime(s); err == nil {
					wait = max(wait, time.Until(d))
				}
			}
		}
		if life.Err() != nil {
			timer.Stop()
			cancel()
			return fail(life.Err())
		}
		if !canRetry || !transient || attempt >= *o.MaxRetries || time.Now().Add(wait).After(end) {
			timer.Stop()
			cancel()
			return fail(e)
		}
		select {
		case <-life.Done():
			timer.Stop()
			cancel()
			return fail(life.Err())
		case <-time.After(wait):
		}
	}
}
func call[T any](ctx context.Context, c *Client, id string, in Input, opts ...RequestOption) (*Response[T], error) {
	r, cancel, op, _, e := c.send(ctx, id, in, opts...)
	if e != nil {
		return nil, e
	}
	defer cancel()
	defer r.Body.Close()
	b, e := io.ReadAll(r.Body)
	if e != nil {
		return nil, e
	}
	out := &Response[T]{Raw: b, Status: r.StatusCode, Headers: r.Header.Clone(), RequestID: requestID(r.Header)}
	if r.StatusCode == 204 || op.Method == "HEAD" || (r.StatusCode >= 300 && r.StatusCode < 400) {
		return out, nil
	}
	for _, m := range op.Media {
		if !strings.Contains(m, "json") {
			return out, nil
		}
	}
	ct := strings.ToLower(strings.Split(r.Header.Get("content-type"), ";")[0])
	if ct != "application/json" && !strings.HasSuffix(ct, "+json") {
		return nil, &APIError{Message: "expected JSON response", RequestID: out.RequestID}
	}
	decoder := json.NewDecoder(bytes.NewReader(b))
	decoder.UseNumber()
	if e = decoder.Decode(&out.Data); e != nil {
		return nil, &APIError{Message: "invalid JSON response", Cause: e, RequestID: out.RequestID}
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		return nil, &APIError{Message: "multiple JSON response values"}
	}
	return out, nil
}
func (c *Client) Call(ctx context.Context, id string, in Input, opts ...RequestOption) (*Response[any], error) {
	return call[any](ctx, c, id, in, opts...)
}
func at(v any, path string) any {
	for _, k := range strings.Split(path, ".") {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[k]
	}
	return v
}
func clone(m map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		out[k] = v
	}
	return out
}
func num(v any, def float64) float64 {
	if v == nil {
		return def
	}
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case int64:
		return float64(n)
	}
	n, e := strconv.ParseFloat(fmt.Sprint(v), 64)
	if e != nil {
		return def
	}
	return n
}
func (c *Client) Iterate(ctx context.Context, id string, in Input, yield func(any) bool, opts ...RequestOption) error {
	p := clone(operations[id].Pagination)
	if len(p) == 0 {
		return errors.New("pagination unavailable")
	}
	in.Query = clone(in.Query)
	if alt, ok := p["pageAlternative"].(map[string]any); ok {
		_, a := in.Query[fmt.Sprint(alt["page"])]
		_, b := in.Query[fmt.Sprint(alt["size"])]
		if a || b {
			items := p["items"]
			p = clone(alt)
			p["kind"] = "page"
			p["items"] = items
		}
	}
	get := func(k string) string { v, _ := p[k].(string); return v }
	kind := get("kind")
	key := get("page")
	if kind == "cursor" {
		key = get("cursor")
	}
	if kind == "offset" {
		key = get("offset")
	}
	seen := map[string]bool{}
	for {
		pos := in.Query[key]
		if pos == nil && kind != "cursor" {
			if kind == "page" {
				pos = 1
			} else {
				pos = 0
			}
		}
		mark := fmt.Sprint(pos)
		if seen[mark] {
			return errors.New("pagination did not advance")
		}
		seen[mark] = true
		r, e := c.Call(ctx, id, in, opts...)
		if e != nil {
			return e
		}
		raw := at(r.Data, get("items"))
		items, ok := raw.([]any)
		if raw != nil && !ok {
			return errors.New("expected page items")
		}
		for _, item := range items {
			if !yield(item) {
				return nil
			}
		}
		if kind == "cursor" {
			if h := get("hasMore"); h != "" {
				more, ok := at(r.Data, h).(bool)
				if !ok {
					return errors.New("missing has_more")
				}
				if !more {
					return nil
				}
			}
			next := at(r.Data, get("next"))
			if next == nil || next == "" {
				if get("hasMore") != "" {
					return errors.New("missing continuation cursor")
				}
				return nil
			}
			in.Query[key] = next
		} else {
			total := -1.0
			if get("total") != "" {
				v := at(r.Data, get("total"))
				total = num(v, -1)
				if total < 0 {
					return errors.New("invalid total")
				}
			}
			sizeKey := get("responseSize")
			if sizeKey == "" {
				sizeKey = get("size")
			}
			size := num(in.Query[get("size")], num(at(r.Data, sizeKey), float64(len(items))))
			offset := num(pos, 0)
			if kind == "page" {
				offset = (offset - 1) * size
			}
			if len(items) == 0 || (total >= 0 && offset+float64(len(items)) >= total) || (total < 0 && float64(len(items)) < size) {
				return nil
			}
			if kind == "offset" {
				in.Query[key] = offset + float64(len(items))
			} else {
				in.Query[key] = num(pos, 1) + 1
			}
		}
	}
}
