package cloud

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// UserAgent is sent with every request. The CLI sets the version.
var UserAgent = "framework-cli/dev"

// Client calls one Framework Cloud server.
type Client struct {
	URL   string // normalized server URL
	Token string // bearer token, or "" for unauthenticated calls
	HTTP  *http.Client
}

// NewClient returns a client with a 30-second timeout.
func NewClient(url, token string) *Client {
	return &Client{URL: url, Token: token, HTTP: &http.Client{Timeout: 30 * time.Second}}
}

// APIError is a non-2xx response. Message comes from the server's JSON body.
type APIError struct {
	Status  int
	Message string
	Code    string // the "error" field, used by the device flow
	// Problems lists Laravel's validation errors, field by field.
	Problems []string
	// Fields are the validation errors by field.
	Fields map[string][]string
}

// FieldProblem returns the server's first validation error for field, or ""
// when err is not a 422 about it.
func FieldProblem(err error, field string) string {
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.Status == http.StatusUnprocessableEntity && len(apiErr.Fields[field]) > 0 {
		return apiErr.Fields[field][0]
	}
	return ""
}

func (e *APIError) Error() string {
	if e.Message != "" {
		msg := fmt.Sprintf("%s (HTTP %d)", e.Message, e.Status)
		if len(e.Problems) > 0 {
			msg += ": " + strings.Join(e.Problems, "; ")
		}
		return msg
	}
	if e.Code != "" {
		return fmt.Sprintf("%s (HTTP %d)", e.Code, e.Status)
	}
	return fmt.Sprintf("request failed (HTTP %d)", e.Status)
}

// UnreachableError is a request that never got a response: a network
// error or a timeout.
type UnreachableError struct {
	Host string
	Err  error
}

func (e *UnreachableError) Error() string { return fmt.Sprintf("cannot reach %s: %v", e.Host, e.Err) }

func (e *UnreachableError) Unwrap() error { return e.Err }

// IsOffline reports whether err means the server is unavailable: it could
// not be reached, or it answered with a 5xx. 401 and 403 are not offline.
func IsOffline(err error) bool {
	var unreachable *UnreachableError
	return errors.As(err, &unreachable) || StatusOf(err) >= 500
}

// StatusOf returns the HTTP status of an APIError, or 0.
func StatusOf(err error) int {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.Status
	}
	return 0
}

// Do sends a request with an optional JSON body and decodes a JSON response
// into out when out is not nil.
func (c *Client) Do(ctx context.Context, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.URL+path, reader)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return c.do(req, out)
}

// do adds the common headers, sends req, and decodes a JSON response into
// out when out is not nil.
func (c *Client) do(req *http.Request, out any) error {
	_, err := c.doHeader(req, out)
	return err
}

// doHeader is do that also returns the response headers.
func (c *Client) doHeader(req *http.Request, out any) (http.Header, error) {
	req.Header.Set("Accept", "application/json")
	header, data, err := c.doRaw(req)
	if err != nil || out == nil {
		return header, err
	}
	if err := json.Unmarshal(data, out); err != nil {
		return nil, fmt.Errorf("unexpected response from %s: %w", Host(c.URL), err)
	}
	return header, nil
}

// doRaw sends req with the common headers and returns the body of a 2xx
// response as is. Other statuses become an *APIError from the JSON body.
func (c *Client) doRaw(req *http.Request) (http.Header, []byte, error) {
	if req.Header.Get("Accept") == "" {
		req.Header.Set("Accept", "application/json")
	}
	req.Header.Set("User-Agent", UserAgent)
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, nil, &UnreachableError{Host: Host(c.URL), Err: err}
	}
	defer resp.Body.Close()
	const maxResponse = 32 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if len(data) > maxResponse {
		return nil, nil, fmt.Errorf("response from %s exceeds 32 MiB", Host(c.URL))
	}
	if err != nil {
		return nil, nil, &UnreachableError{Host: Host(c.URL), Err: err}
	}

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		apiErr := &APIError{Status: resp.StatusCode}
		var payload struct {
			Message string              `json:"message"`
			Error   string              `json:"error"`
			Errors  map[string][]string `json:"errors"`
		}
		if json.Unmarshal(data, &payload) == nil {
			apiErr.Message, apiErr.Code, apiErr.Fields = payload.Message, payload.Error, payload.Errors
			fields := make([]string, 0, len(payload.Errors))
			for field := range payload.Errors {
				fields = append(fields, field)
			}
			sort.Strings(fields)
			for _, field := range fields {
				for _, problem := range payload.Errors[field] {
					if problem != payload.Message {
						apiErr.Problems = append(apiErr.Problems, problem)
					}
				}
			}
		}
		return nil, nil, apiErr
	}
	return resp.Header, data, nil
}

// Me is the response of GET /api/v1/me.
type Me struct {
	Kind    string `json:"kind"` // "user" or "project"
	Name    string `json:"name"`
	Email   string `json:"email"`
	Project string `json:"project"`
}

// Who describes the token's owner for messages.
func (m Me) Who() string {
	switch {
	case m.Email != "":
		return m.Email
	case m.Project != "":
		return "project " + m.Project
	default:
		return "an authenticated token"
	}
}

// Me identifies the token.
func (c *Client) Me(ctx context.Context) (Me, error) {
	var me Me
	err := c.Do(ctx, http.MethodGet, "/api/v1/me", nil, &me)
	return me, err
}

// RevokeToken revokes the client's own token with DELETE /api/v1/token.
func (c *Client) RevokeToken(ctx context.Context) error {
	return c.Do(ctx, http.MethodDelete, "/api/v1/token", nil, nil)
}

// Project is one entry of GET /api/v1/projects.
type Project struct {
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	ProjectType string `json:"project_type"`
	Language    string `json:"language"`
	Description string `json:"description"`
	CreatedAt   string `json:"created_at"`
}

// Projects lists the signed-in user's projects.
func (c *Client) Projects(ctx context.Context) ([]Project, error) {
	var resp struct {
		Projects []Project `json:"projects"`
	}
	err := c.Do(ctx, http.MethodGet, "/api/v1/projects", nil, &resp)
	return resp.Projects, err
}

// ProjectLayers fetches the signed-in user's project by slug as a layers
// envelope (raw JSON, validated by the caller).
func (c *Client) ProjectLayers(ctx context.Context, slug string) (json.RawMessage, error) {
	var raw json.RawMessage
	err := c.Do(ctx, http.MethodGet, "/api/v1/projects/"+url.PathEscape(slug)+"/layers", nil, &raw)
	return raw, err
}

// PullLayers fetches the layers of the project a project token belongs to.
func (c *Client) PullLayers(ctx context.Context) (json.RawMessage, error) {
	raw, _, err := c.Pull(ctx)
	return raw, err
}

// ProjectsDirHeader carries the project owner's Projects folder on
// GET /api/v1/projects/pull, percent-encoded UTF-8. Servers omit it when the
// owner has none, and older servers never send it.
const ProjectsDirHeader = "Framework-Projects-Dir"

// Pull fetches the layers of the project a project token belongs to, and the
// owner's Projects folder from the Framework-Projects-Dir header ("" when
// absent).
func (c *Client) Pull(ctx context.Context) (json.RawMessage, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL+"/api/v1/projects/pull", nil)
	if err != nil {
		return nil, "", err
	}
	var raw json.RawMessage
	header, err := c.doHeader(req, &raw)
	if err != nil {
		return nil, "", err
	}
	return raw, DecodeProjectsDir(header.Get(ProjectsDirHeader)), nil
}

// DecodeProjectsDir decodes a Framework-Projects-Dir header value. A value
// that isn't valid percent-encoding counts as absent.
func DecodeProjectsDir(value string) string {
	decoded, err := url.PathUnescape(value)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(decoded)
}

// ProjectsDir returns the Projects folder set in the user's Framework Cloud
// Settings, projects_dir on GET /api/v1/defaults, or "" when unset.
func (c *Client) ProjectsDir(ctx context.Context) (string, error) {
	var defaults struct {
		ProjectsDir *string `json:"projects_dir"`
	}
	if err := c.Do(ctx, http.MethodGet, "/api/v1/defaults", nil, &defaults); err != nil {
		return "", err
	}
	if defaults.ProjectsDir == nil {
		return "", nil
	}
	return strings.TrimSpace(*defaults.ProjectsDir), nil
}

// PullToken is a new project token and the server that issued it.
type PullToken struct {
	Token string `json:"token"`
	URL   string `json:"url"`
}

// NewPullToken mints a project token for the user's project. Every call
// creates a new token, which the user can revoke on the project page.
func (c *Client) NewPullToken(ctx context.Context, slug, name string) (PullToken, error) {
	var token PullToken
	err := c.Do(ctx, http.MethodPost, "/api/v1/projects/"+url.PathEscape(slug)+"/pull-tokens", map[string]string{"name": name}, &token)
	return token, err
}
