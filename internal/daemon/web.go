package daemon

import (
	"github.com/sushidev-team/lola/internal/config"
)

func (d *Daemon) syncWeb() error {
	if d.shutdownCtx == nil {
		return nil
	}
	err := d.web.Sync(d.shutdownCtx, d.home, d.log, func() config.WebConfig {
		d.mu.Lock()
		defer d.mu.Unlock()
		return d.cfg.Web
	})
	if err != nil {
		d.log.Printf("web: listener disabled: %v", err)
	}
	return err
}
