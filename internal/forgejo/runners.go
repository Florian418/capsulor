package forgejo

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/Florian418/capsulor/internal/decision"
)

// runner holds the useful fields of a Forgejo response.
type runner struct {
	ID        int64    `json:"id"`
	Name      string   `json:"name"`
	Labels    []string `json:"labels"`
	Ephemeral bool     `json:"ephemeral"`
	OwnerID   int64    `json:"owner_id"` // the runner's organization; zero for a runner of the instance or of a repository
}

// Runners returns the runners of the organization and those of the whole instance. Forgejo delivers them
// page by page: an incomplete list is an error, because it could hide a foreign runner.
func (c *Client) Runners(ctx context.Context) ([]decision.Runner, error) {
	var all []decision.Runner
	for page := 1; ; page++ {
		runners, total, err := c.runnersPage(ctx, page)
		if err != nil {
			return nil, fmt.Errorf("reading runners, page %d: %w", page, err)
		}
		all = append(all, runners...)
		if len(all) >= total {
			return all, nil
		}
		if len(runners) == 0 {
			return nil, fmt.Errorf("reading runners: received %d of %d announced", len(all), total)
		}
	}
}

// runnersPage reads one page, and the total number of runners announced by Forgejo.
func (c *Client) runnersPage(ctx context.Context, page int) ([]decision.Runner, int, error) {
	var received []runner
	header, err := c.get(ctx, fmt.Sprintf("?visible=true&limit=50&page=%d", page), &received)
	if err != nil {
		return nil, 0, err
	}
	total, err := strconv.Atoi(header.Get("X-Total-Count"))
	if err != nil {
		return nil, 0, errors.New("missing or unreadable total number of runners")
	}

	var runners []decision.Runner
	for _, runner := range received {
		if runner.ID == 0 {
			return nil, 0, errors.New("missing id")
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
