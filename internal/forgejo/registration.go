package forgejo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
)

// Secret est un texte qui s'affiche masqué, dans un message comme dans un journal. string(secret) donne
// sa vraie valeur.
type Secret string

const hiddenSecret = "[masqué]"

func (Secret) String() string               { return hiddenSecret }
func (Secret) GoString() string             { return hiddenSecret }
func (Secret) MarshalText() ([]byte, error) { return []byte(hiddenSecret), nil }

// Registration (inscription) est ce qu'il faut à une capsule pour se présenter à Forgejo.
type Registration struct {
	ID    int64
	UUID  string
	Token Secret
}

// CreateRunner inscrit un runner éphémère : il ne servira que pour un seul job.
func (c *Client) CreateRunner(ctx context.Context, name string) (Registration, error) {
	body, err := json.Marshal(map[string]any{"name": name, "ephemeral": true})
	if err != nil {
		return Registration{}, err
	}
	response, err := c.send(ctx, http.MethodPost, "", body)
	if err != nil {
		return Registration{}, fmt.Errorf("création du runner : %w", err)
	}
	defer response.Body.Close()

	var created struct {
		ID    int64  `json:"id"`
		UUID  string `json:"uuid"`
		Token string `json:"token"`
	}
	if err := decode(response, http.StatusCreated, &created); err != nil {
		return Registration{}, fmt.Errorf("création du runner : %w", err)
	}
	if created.ID == 0 || created.UUID == "" || created.Token == "" {
		return Registration{}, errors.New("création du runner : id, uuid ou jeton absent")
	}
	return Registration{ID: created.ID, UUID: created.UUID, Token: Secret(created.Token)}, nil
}

// DeleteRunner supprime un runner. S'il a déjà disparu, le but est atteint : ce n'est pas une erreur.
func (c *Client) DeleteRunner(ctx context.Context, id int64) error {
	response, err := c.send(ctx, http.MethodDelete, fmt.Sprintf("/%d", id), nil)
	if err != nil {
		return fmt.Errorf("suppression du runner %d : %w", id, err)
	}
	defer response.Body.Close()

	switch response.StatusCode {
	case http.StatusNoContent, http.StatusNotFound:
		return nil
	default:
		return fmt.Errorf("suppression du runner %d : %w", id, unexpectedStatus(response))
	}
}
