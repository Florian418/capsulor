package forgejo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
)

// Secret is a text that prints as hidden, in a message as well as in a log. string(secret) returns its
// real value.
type Secret string

const hiddenSecret = "[hidden]"

func (Secret) String() string               { return hiddenSecret }
func (Secret) GoString() string             { return hiddenSecret }
func (Secret) MarshalText() ([]byte, error) { return []byte(hiddenSecret), nil }

// Registration is what a capsule needs to introduce itself to Forgejo.
type Registration struct {
	ID    int64
	UUID  string
	Token Secret
}

// CreateRunner registers an ephemeral runner: it will be valid for a single job.
func (c *Client) CreateRunner(ctx context.Context, name string) (Registration, error) {
	body, err := json.Marshal(map[string]any{"name": name, "ephemeral": true})
	if err != nil {
		return Registration{}, err
	}
	response, err := c.send(ctx, http.MethodPost, "", body)
	if err != nil {
		return Registration{}, fmt.Errorf("creating the runner: %w", err)
	}
	defer response.Body.Close()

	var created struct {
		ID    int64  `json:"id"`
		UUID  string `json:"uuid"`
		Token string `json:"token"`
	}
	if err := decode(response, http.StatusCreated, &created); err != nil {
		return Registration{}, fmt.Errorf("creating the runner: %w", err)
	}
	if created.ID == 0 || created.UUID == "" || created.Token == "" {
		return Registration{}, errors.New("creating the runner: missing id, uuid or token")
	}
	return Registration{ID: created.ID, UUID: created.UUID, Token: Secret(created.Token)}, nil
}

// DeleteRunner deletes a runner. If it is already gone, the goal is reached: this is not an error.
func (c *Client) DeleteRunner(ctx context.Context, id int64) error {
	response, err := c.send(ctx, http.MethodDelete, fmt.Sprintf("/%d", id), nil)
	if err != nil {
		return fmt.Errorf("deleting runner %d: %w", id, err)
	}
	defer response.Body.Close()

	switch response.StatusCode {
	case http.StatusNoContent, http.StatusNotFound:
		return nil
	default:
		return fmt.Errorf("deleting runner %d: %w", id, unexpectedStatus(response))
	}
}
