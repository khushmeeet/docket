package cli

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
	"os"
	"strings"
	"time"

	"github.com/khushmeeet/docket/internal/api"
)

// client sends requests to the JSON API of a Docket server.
type client struct {
	base string // http://127.0.0.1:8080
	http *http.Client
}

func newClient(server string) (*client, error) {
	if !strings.Contains(server, "://") {
		server = "http://" + server
	}
	u, err := url.Parse(server)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, usagef("%q is not a server address. Use, for example, http://127.0.0.1:8080.", server)
	}
	// The time covers a server that must first start, as on Fly.io.
	return &client{base: strings.TrimRight(u.String(), "/"), http: &http.Client{Timeout: time.Minute}}, nil
}

// imageTimeout covers a server that must first start, and then all the time that it gives
// to one request: 2.5 minutes, see cmd/docket.
const imageTimeout = 4 * time.Minute

// forImages gives a client with the time to send or read an image over a slow connection.
func (c *client) forImages() *client {
	return &client{base: c.base, http: &http.Client{Timeout: imageTimeout}}
}

// apiError is an answer that is not a success.
type apiError struct {
	status int
	msg    string
}

func (e *apiError) Error() string { return e.msg }

// path joins the parts of an API path, and escapes them.
func path(parts ...string) string {
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return "/api/" + strings.Join(parts, "/")
}

// do sends in as JSON, unless it is nil, and reads the answer into out.
func (c *client) do(ctx context.Context, method, path string, in, out any) error {
	res, err := c.send(ctx, method, path, in)
	if err != nil {
		return err
	}
	return c.read(res, out)
}

// upload posts an image file as it is, and reads the answer into out.
func (c *client) upload(ctx context.Context, path string, file io.Reader, out any) error {
	res, err := c.forImages().sendBody(ctx, http.MethodPost, path, "application/octet-stream", file, "application/json")
	if err != nil {
		return err
	}
	return c.read(res, out)
}

func (c *client) read(res *http.Response, out any) error {
	defer res.Body.Close()
	if err := json.NewDecoder(res.Body).Decode(out); err != nil {
		return fmt.Errorf("cannot read the answer of %s: %w", c.base, err)
	}
	return nil
}

// send gives the answer to a request when it is a success with JSON. The caller closes its body.
func (c *client) send(ctx context.Context, method, path string, in any) (*http.Response, error) {
	if in == nil {
		return c.sendBody(ctx, method, path, "", nil, "application/json")
	}
	b, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	return c.sendBody(ctx, method, path, "application/json", bytes.NewReader(b), "application/json")
}

// sendBody sends a body of the type ctype, if there is one. It gives the answer when it is
// a success and its type starts with want. The caller closes the body of the answer.
func (c *client) sendBody(ctx context.Context, method, path, ctype string, body io.Reader, want string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return nil, err
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	res, err := c.http.Do(req)
	// A connection that is not made in time is a server that dk cannot reach.
	var op *net.OpError
	if os.IsTimeout(err) && !(errors.As(err, &op) && op.Op == "dial") {
		return nil, fmt.Errorf("the request to Docket at %s took too long: %w", c.base, err)
	}
	if err != nil {
		return nil, fmt.Errorf("cannot reach Docket: %w\nIs the server running at %s? Set its address with \"dk config server ADDRESS\", DOCKET_URL or --server", err, c.base)
	}
	if res.StatusCode == http.StatusOK && strings.HasPrefix(res.Header.Get("Content-Type"), want) {
		return res, nil
	}
	isJSON := strings.HasPrefix(res.Header.Get("Content-Type"), "application/json")
	defer res.Body.Close()
	text, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	var e api.Error
	switch {
	case isJSON && json.Unmarshal(text, &e) == nil && e.Error != "":
		return nil, &apiError{res.StatusCode, e.Error}
	case strings.HasPrefix(res.Header.Get("Content-Type"), "text/plain"):
		return nil, &apiError{res.StatusCode, strings.TrimSpace(string(text))}
	}
	// A page where the API should be, or no image. This is not "not found": the task may well exist.
	return nil, fmt.Errorf("%s answered %s, but not as Docket does. It is not Docket, or a Docket from before dk; update the server", c.base, res.Status)
}
