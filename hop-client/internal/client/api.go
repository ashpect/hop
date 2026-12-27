package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// API calls the hop server. The client always calls the server, never the
// other way round (03-client-execution.md, "The idea").
type API struct {
	Base  string // the server's address, such as http://127.0.0.1:3931
	Token string // a JWT while signing in, then the device credential
}

// HTTPError is a reply that was not a success: its status and its text.
type HTTPError struct {
	Status int
	Text   string
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("the hop server answered %d: %s", e.Status, e.Text)
}

// ErrSignedOut means the server no longer knows this device's credential.
var ErrSignedOut = errors.New("This device was removed, or its sign in ended. Run hop init again.")

// Call sends in as JSON (nil for no body) and reads a 2xx reply into out. It
// gives the status, and an *HTTPError for any other status.
func (a *API) Call(ctx context.Context, method, path string, in, out any) (int, error) {
	var body io.Reader
	if in != nil {
		var data bytes.Buffer
		enc := json.NewEncoder(&data)
		enc.SetEscapeHTML(false) // the server counts bytes: <, > and & are one each
		if err := enc.Encode(in); err != nil {
			return 0, err
		}
		body = &data
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(a.Base, "/")+path, body)
	if err != nil {
		return 0, err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if a.Token != "" {
		req.Header.Set("Authorization", "Bearer "+a.Token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return resp.StatusCode, err
	}
	if resp.StatusCode/100 != 2 {
		return resp.StatusCode, &HTTPError{Status: resp.StatusCode, Text: strings.TrimSpace(string(data))}
	}
	if out != nil && len(bytes.TrimSpace(data)) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return resp.StatusCode, fmt.Errorf("client.API.Call: %s %s: %w", method, path, err)
		}
	}
	return resp.StatusCode, nil
}

// signedOut reports whether err means the device credential stopped working.
func signedOut(err error) bool {
	var he *HTTPError
	return errors.As(err, &he) && he.Status == http.StatusUnauthorized
}
