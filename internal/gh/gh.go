// Package gh wraps the GitHub CLI the user is already signed in to.
package gh

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/bjhara/sandbox-studio/internal/run"
)

// Client drives the gh program.
type Client struct {
	Run     run.Runner
	Program string
}

// User is the signed-in GitHub account.
type User struct {
	ID    int64  `json:"id"`
	Login string `json:"login"`
	Name  string `json:"name"`
}

// NoReplyEmail is an address GitHub always treats as verified for the account.
func (u User) NoReplyEmail() string {
	return fmt.Sprintf("%d+%s@users.noreply.github.com", u.ID, u.Login)
}

// Repo is a repository the user can reach.
type Repo struct {
	FullName    string    `json:"full_name"`
	Description string    `json:"description"`
	Private     bool      `json:"private"`
	Default     string    `json:"default_branch"`
	PushedAt    time.Time `json:"pushed_at"`
}

// Error is a failed gh call.
type Error struct{ Message string }

func (e *Error) Error() string { return e.Message }

// ErrSignedOut means gh has no GitHub session.
var ErrSignedOut = errors.New("the GitHub CLI is not signed in")

// ErrMissingScope means the gh session lacks a permission.
var ErrMissingScope = errors.New("the GitHub CLI needs an extra permission")

func (c *Client) program() string {
	if c.Program != "" {
		return c.Program
	}
	return "gh"
}

func (c *Client) call(ctx context.Context, stdin string, args ...string) (string, error) {
	res, err := c.Run.Run(ctx, run.Cmd{Name: c.program(), Args: args, Stdin: stdin})
	if err != nil {
		return "", err
	}
	if res.Code == 0 {
		return res.Stdout, nil
	}
	msg := strings.TrimSpace(res.Stderr)
	switch {
	case strings.Contains(msg, "gh auth login"), strings.Contains(msg, "HTTP 401"):
		return "", ErrSignedOut
	case strings.Contains(msg, "needs the \""):
		return "", ErrMissingScope
	}
	return "", &Error{Message: strings.TrimPrefix(msg, "gh: ")}
}

func (c *Client) api(ctx context.Context, into any, args ...string) error {
	out, err := c.call(ctx, "", append([]string{"api"}, args...)...)
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(out), into)
}

// Me returns the signed-in user.
func (c *Client) Me(ctx context.Context) (User, error) {
	var u User
	return u, c.api(ctx, &u, "user")
}

// Token returns the session token, to be stored in Docker's secret store.
func (c *Client) Token(ctx context.Context) (string, error) {
	out, err := c.call(ctx, "", "auth", "token")
	return strings.TrimSpace(out), err
}

// Repos returns the most recently pushed repositories, newest first.
func (c *Client) Repos(ctx context.Context) ([]Repo, error) {
	out := []Repo{}
	for page := 1; page <= 3; page++ {
		var batch []Repo
		if err := c.api(ctx, &batch, fmt.Sprintf("user/repos?sort=pushed&per_page=100&page=%d", page)); err != nil {
			return nil, err
		}
		out = append(out, batch...)
		if len(batch) < 100 {
			break
		}
	}
	return out, nil
}

// Branches lists branch names of a repository.
func (c *Client) Branches(ctx context.Context, fullName string) ([]string, error) {
	var raw []struct {
		Name string `json:"name"`
	}
	if err := c.api(ctx, &raw, "repos/"+fullName+"/branches?per_page=100"); err != nil {
		return nil, err
	}
	out := make([]string, len(raw))
	for i, b := range raw {
		out[i] = b.Name
	}
	return out, nil
}

// CreateRepo makes an empty repository on the user's account.
func (c *Client) CreateRepo(ctx context.Context, name, description string, private bool) (Repo, error) {
	var r Repo
	err := c.api(ctx, &r, "user/repos", "--method", "POST",
		"-f", "name="+name, "-f", "description="+description, "-F", fmt.Sprintf("private=%t", private))
	return r, err
}

// SigningKeys returns the public signing keys on a user's account. This is
// public information and needs no extra permission.
func (c *Client) SigningKeys(ctx context.Context, login string) ([]string, error) {
	var raw []struct {
		Key string `json:"key"`
	}
	if err := c.api(ctx, &raw, "users/"+login+"/ssh_signing_keys?per_page=100"); err != nil {
		return nil, err
	}
	out := make([]string, len(raw))
	for i, k := range raw {
		out[i] = k.Key
	}
	return out, nil
}

// AddSigningKey registers a public key for commit signing only. It cannot be
// used to sign in or push.
func (c *Client) AddSigningKey(ctx context.Context, title, key string) error {
	var ignored map[string]any
	return c.api(ctx, &ignored, "user/ssh_signing_keys", "--method", "POST", "-f", "title="+title, "-f", "key="+key)
}
