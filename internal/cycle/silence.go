package cycle

import (
	"time"

	"github.com/Florian418/capsulor/internal/decision"
)

// silence retient qui ne répond plus. Sa valeur zéro : tout le monde répond.
type silence struct {
	forgejo bool
	proxmox bool
}

// logSilence signale une panne à son début, quand elle change de forme, puis à son retour. Entre-temps,
// le même message reviendrait à chaque passage.
func (c *Cycle) logSilence(observation decision.Observation, err error) {
	previous := c.silence
	c.silence = silence{forgejo: !observation.ForgejoOK, proxmox: !observation.ProxmoxOK}
	if c.silence == previous {
		return
	}

	everyoneAnswers := silence{}
	if c.silence == everyoneAnswers {
		duration := c.now().Sub(c.silentSince).Round(time.Second)
		c.logger.Info("Forgejo et Proxmox répondent de nouveau", "duration", duration.String())
		return
	}
	if previous == everyoneAnswers {
		c.silentSince = c.now()
	}
	c.logger.Warn("observation incomplète : aucun job lancé jusqu'au retour", "error", err)
}
