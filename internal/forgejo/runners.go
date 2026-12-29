package forgejo

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/Florian418/capsulor/internal/decision"
)

// runner reprend les champs utiles d'une réponse de Forgejo.
type runner struct {
	ID        int64    `json:"id"`
	Name      string   `json:"name"`
	Labels    []string `json:"labels"`
	Ephemeral bool     `json:"ephemeral"`
	OwnerID   int64    `json:"owner_id"` // organisation du runner ; zéro pour un runner de l'instance ou d'un dépôt
}

// Runners donne les runners de l'organisation et ceux de toute l'instance. Forgejo les livre page par
// page : une liste incomplète est une erreur, car elle pourrait cacher un runner étranger.
func (c *Client) Runners(ctx context.Context) ([]decision.Runner, error) {
	var all []decision.Runner
	for page := 1; ; page++ {
		runners, total, err := c.runnersPage(ctx, page)
		if err != nil {
			return nil, fmt.Errorf("lecture des runners, page %d : %w", page, err)
		}
		all = append(all, runners...)
		if len(all) >= total {
			return all, nil
		}
		if len(runners) == 0 {
			return nil, fmt.Errorf("lecture des runners : %d reçus sur %d annoncés", len(all), total)
		}
	}
}

// runnersPage lit une page, et le nombre total de runners annoncé par Forgejo.
func (c *Client) runnersPage(ctx context.Context, page int) ([]decision.Runner, int, error) {
	var received []runner
	header, err := c.get(ctx, fmt.Sprintf("?visible=true&limit=50&page=%d", page), &received)
	if err != nil {
		return nil, 0, err
	}
	total, err := strconv.Atoi(header.Get("X-Total-Count"))
	if err != nil {
		return nil, 0, errors.New("nombre total de runners absent ou illisible")
	}

	var runners []decision.Runner
	for _, runner := range received {
		if runner.ID == 0 {
			return nil, 0, errors.New("id absent")
		}
		runners = append(runners, decision.Runner{
			ID:             runner.ID,
			Name:           runner.Name,
			Labels:         runner.Labels,
			Ephemeral:      runner.Ephemeral,
			InOrganization: runner.OwnerID != 0,
		})
	}
	return runners, total, nil
}
