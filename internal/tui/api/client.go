// Package api talks to a nixos-manager server the way its web page does: the
// same routes, with the session the login password gives.
package api

import (
	"bufio"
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
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	sessionCookie = "nixmgr_session"
	browserCookie = "nixmgr_browser" // a client that logged in before: spared the global login limit
	maxReply      = 256 << 20        // a fleet's evaluation or closure is megabytes; this only stops a runaway
)

// Client is one server and the session with it.
type Client struct {
	Base string // scheme and host, without a final /
	// Wait runs what blocks on the network; the app lets the screen go on meanwhile.
	Wait func(func())
	// LoggedOut is called when the server no longer accepts the session.
	LoggedOut func()

	file  string        // where the session is kept
	limit time.Duration // for an answer: a network that went away does not say so for a quarter of an hour
	http  *http.Client
	mu    sync.Mutex
	keys  map[string]string // cookies by name
}

func (c *Client) key(name string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.keys[name]
}

// Error is what the server answered instead of a result.
type Error struct {
	Status int // 0: it could not be reached
	Msg    string
	Body   []byte // the reply, for routes that say more than the message
}

func (e *Error) Error() string { return e.Msg }

// Is reports whether err is the server's answer with this status.
func Is(err error, status int) bool {
	var e *Error
	return errors.As(err, &e) && e.Status == status
}

// New is a client of the server at base; state is the folder that keeps the session.
func New(base, state string) (*Client, error) {
	if !strings.Contains(base, "://") {
		base = "http://" + base
	}
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("%q is not the address of a nixos-manager, such as http://nixos-manager.home.lan:8080", base)
	}
	if u.User != nil || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" {
		return nil, fmt.Errorf("give the address of nixos-manager only, such as %s://%s", u.Scheme, u.Host)
	}
	c := &Client{
		Base: u.Scheme + "://" + u.Host, Wait: func(fn func()) { fn() }, LoggedOut: func() {},
		file: filepath.Join(state, "session.json"), limit: time.Minute, keys: map[string]string{},
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DialContext = (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	c.http = &http.Client{Transport: tr, CheckRedirect: func(r *http.Request, _ []*http.Request) error {
		// Following it could send the password somewhere else, and turns a POST into a GET.
		return fmt.Errorf("the server sends this address on to %s://%s: use that one", r.URL.Scheme, r.URL.Host)
	}}
	c.load()
	return c, nil
}

// load reads the session kept for this server.
func (c *Client) load() {
	b, err := os.ReadFile(c.file)
	if err != nil {
		return
	}
	saved := map[string]map[string]string{}
	if json.Unmarshal(b, &saved) == nil && saved[c.Base] != nil {
		c.keys = saved[c.Base]
	}
}

// save keeps the session, never the password, for this user alone.
func (c *Client) save() error {
	saved := map[string]map[string]string{}
	if b, err := os.ReadFile(c.file); err == nil {
		json.Unmarshal(b, &saved) // unreadable: replaced
	}
	if saved == nil {
		saved = map[string]map[string]string{}
	}
	c.mu.Lock()
	saved[c.Base] = c.keys
	b, err := json.MarshalIndent(saved, "", "  ")
	c.mu.Unlock()
	if err != nil {
		return err
	}
	return WriteFile(c.file, b)
}

// WriteFile replaces a file only this user can read, whole or not at all.
func WriteFile(path string, b []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".new-*") // 0600
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(b)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func (c *Client) request(ctx context.Context, method, path string, body any) (*http.Response, error) {
	var rd io.Reader
	if method != http.MethodGet {
		if body == nil {
			body = struct{}{}
		}
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.Base+path, rd)
	if err != nil {
		return nil, err
	}
	if rd != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if v := c.key(sessionCookie); v != "" {
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: v})
	}
	if v := c.key(browserCookie); v != "" && path == "/api/login" {
		req.AddCookie(&http.Cookie{Name: browserCookie, Value: v})
	}
	resp, err := c.http.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		if errors.Is(err, context.DeadlineExceeded) {
			err = errors.New("no answer")
		}
		return nil, &Error{Msg: fmt.Sprintf("Cannot reach %s: %v", c.Base, err)}
	}
	return resp, nil
}

// do sends a request and decodes the reply into out, unless out is nil.
func (c *Client) do(method, path string, body, out any) (err error) {
	limit := c.limit
	if method != http.MethodGet { // git waits for its remote
		limit = 10 * time.Minute
	}
	c.Wait(func() {
		ctx, cancel := context.WithTimeout(context.Background(), limit)
		defer cancel()
		var resp *http.Response
		if resp, err = c.request(ctx, method, path, body); err != nil {
			return
		}
		defer resp.Body.Close()
		if err = replyError(resp); err != nil || out == nil || resp.StatusCode == http.StatusNoContent {
			return
		}
		dec := json.NewDecoder(io.LimitReader(resp.Body, maxReply))
		dec.UseNumber() // an option's value goes back as it came
		if e := dec.Decode(out); e != nil {
			err = &Error{Status: resp.StatusCode, Msg: "nixos-manager's answer cannot be read: " + e.Error()}
		}
	})
	if Is(err, http.StatusUnauthorized) && path != "/api/login" {
		c.LoggedOut()
	}
	return err
}

func replyError(resp *http.Response) error {
	if resp.StatusCode < 300 {
		return nil
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var in struct{ Error string }
	msg := ""
	if json.Unmarshal(b, &in) == nil {
		msg = in.Error
	} else if t := strings.TrimSpace(string(b)); !strings.HasPrefix(t, "<") { // a proxy's error page says nothing here
		msg = t
	}
	if msg == "" {
		msg = resp.Status
	}
	return &Error{Status: resp.StatusCode, Msg: msg, Body: b}
}

// HasSession says whether there is a session to try.
func (c *Client) HasSession() bool { return c.key(sessionCookie) != "" }

// Login trades the password for a session, which is kept for the next start.
func (c *Client) Login(password string) (err error) {
	c.Wait(func() {
		ctx, cancel := context.WithTimeout(context.Background(), c.limit)
		defer cancel()
		var resp *http.Response
		if resp, err = c.request(ctx, http.MethodPost, "/api/login", map[string]string{"password": password}); err != nil {
			return
		}
		defer resp.Body.Close()
		if err = replyError(resp); err != nil {
			return
		}
		keys := map[string]string{}
		for _, k := range resp.Cookies() {
			if k.Name == sessionCookie || k.Name == browserCookie {
				keys[k.Name] = k.Value
			}
		}
		if keys[sessionCookie] == "" {
			err = &Error{Msg: c.Base + " is not a nixos-manager"}
			return
		}
		c.mu.Lock()
		c.keys = keys
		c.mu.Unlock()
	})
	if err != nil {
		return err
	}
	if err := c.save(); err != nil {
		return fmt.Errorf("logged in, but the session cannot be kept for the next start: %w", err)
	}
	return nil
}

// Logout ends the session on the server and forgets it here.
func (c *Client) Logout() error {
	err := c.do(http.MethodPost, "/api/logout", nil, nil)
	if err != nil && !Is(err, http.StatusUnauthorized) {
		return err
	}
	return c.Forget()
}

// Forget drops the session kept here.
func (c *Client) Forget() error {
	c.mu.Lock()
	delete(c.keys, sessionCookie)
	c.mu.Unlock()
	return c.save()
}

// Follow streams a job's output until it ends or ctx does, and returns the
// state it ended in, "" when the stream broke. Every (re)connection sends the
// log from its start: restart says so.
func (c *Client) Follow(ctx context.Context, id string, restart func(), output func(string)) string {
	for try := 0; ctx.Err() == nil; try++ {
		state, err := c.follow(ctx, id, restart, output)
		if state != "" {
			return state
		}
		var e *Error
		if errors.As(err, &e) && e.Status >= 400 || try >= 5 { // the job is gone, or we are logged out
			return ""
		}
		select { // the server restarts, or a proxy closed the idle stream
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
	return ""
}

func (c *Client) follow(ctx context.Context, id string, restart func(), output func(string)) (string, error) {
	resp, err := c.request(ctx, http.MethodGet, "/api/jobs/"+url.PathEscape(id)+"/events", nil)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if err := replyError(resp); err != nil {
		return "", err
	}
	restart()
	event := ""
	rd := bufio.NewReader(resp.Body)
	for {
		line, err := rd.ReadString('\n')
		if err != nil {
			return "", err
		}
		line = strings.TrimRight(line, "\r\n")
		if v, ok := strings.CutPrefix(line, "event: "); ok {
			event = v
			continue
		}
		data, ok := strings.CutPrefix(line, "data: ")
		if !ok {
			continue
		}
		switch event {
		case "output":
			var s string
			if json.Unmarshal([]byte(data), &s) == nil {
				output(s)
			}
		case "done":
			var in struct{ State string }
			json.Unmarshal([]byte(data), &in)
			return in.State, nil
		}
	}
}

// Download writes a file of the server to w, until it is whole or ctx ends.
func (c *Client) Download(ctx context.Context, path string, w io.Writer) (err error) {
	c.Wait(func() {
		var resp *http.Response
		if resp, err = c.request(ctx, http.MethodGet, path, nil); err != nil {
			return
		}
		defer resp.Body.Close()
		if err = replyError(resp); err == nil {
			_, err = io.Copy(w, resp.Body)
		}
	})
	if Is(err, http.StatusUnauthorized) {
		c.LoggedOut()
	}
	return err
}
