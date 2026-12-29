package cycle

import (
	"time"

	"github.com/Florian418/capsulor/internal/decision"
)

// silence records who no longer answers. Its zero value: everyone answers.
type silence struct {
	forgejo bool
	proxmox bool
}

// logSilence reports an outage when it starts, when it changes shape, then when it ends. In between, the
// same message would come back on every cycle.
func (c *Cycle) logSilence(observation decision.Observation, err error) {
	previous := c.silence
	c.silence = silence{forgejo: !observation.ForgejoOK, proxmox: !observation.ProxmoxOK}
	if c.silence == previous {
		return
	}

	everyoneAnswers := silence{}
	if c.silence == everyoneAnswers {
		duration := c.now().Sub(c.silentSince).Round(time.Second)
		c.logger.Info("Forgejo and Proxmox are answering again", "duration", duration.String())
		return
	}
	if previous == everyoneAnswers {
		c.silentSince = c.now()
	}
	c.logger.Warn("incomplete observation: no job launched until they answer", "error", err)
}
