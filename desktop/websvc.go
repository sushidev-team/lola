package desktop

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"

	"github.com/sushidev-team/lola/internal/config"
	"github.com/sushidev-team/lola/internal/protocol"
	"github.com/sushidev-team/lola/internal/webaccess"
)

// Browser credentials can be managed only on the host. This DTO is independent
// of SaveSettings so a stale settings form cannot reactivate a disabled listener.
type WebAccessDTO struct {
	Enabled     bool     `json:"enabled"`
	Addresses   []string `json:"addresses"`
	Bind        string   `json:"bind"`
	Port        int      `json:"port"`
	Username    string   `json:"username"`
	URL         string   `json:"url"`
	Fingerprint string   `json:"fingerprint"`
	CustomTLS   bool     `json:"customTLS"`
	Problem     string   `json:"problem"`
}

func (s *ConfigService) WebAccess() (WebAccessDTO, error) {
	cfg, _, err := loadConfig()
	if err != nil {
		return WebAccessDTO{}, err
	}
	w := cfg.Web
	dto := WebAccessDTO{Enabled: w.Enabled, Bind: w.Bind, Port: w.Port, Username: "lola", CustomTLS: w.Cert != ""}
	if dto.Bind == "" {
		dto.Bind = "127.0.0.1"
	}
	if dto.Port == 0 {
		dto.Port = config.DefaultWebPort
	}
	dto.Addresses = []string{"127.0.0.1"}
	if dto.Bind != "127.0.0.1" {
		dto.Addresses = append(dto.Addresses, dto.Bind)
	}
	addrs, _ := net.InterfaceAddrs()
	for _, addr := range addrs {
		if p, err := netip.ParsePrefix(addr.String()); err == nil && p.Addr().IsPrivate() {
			dto.Addresses = append(dto.Addresses, p.Addr().String())
		}
	}
	slices.Sort(dto.Addresses[1:])
	dto.Addresses = slices.Compact(dto.Addresses)
	if !w.Enabled {
		return dto, nil
	}
	home, err := config.Home()
	if err != nil {
		return dto, err
	}
	id, err := webaccess.Load(home, w)
	if err != nil {
		dto.Problem = err.Error()
		return dto, nil
	}
	dto.Username = id.User()
	dto.URL = "https://" + id.Host()
	dto.Fingerprint = id.Fingerprint()
	return dto, nil
}

// ConfigureWebAccess replaces the owner login. The password is write-only.
func (s *ConfigService) ConfigureWebAccess(bind string, port int, username, password string) error {
	cfg, path, err := loadConfig()
	if err != nil {
		return err
	}
	cfg.Web.Enabled, cfg.Web.Bind, cfg.Web.Port = true, bind, port
	if err := cfg.Validate(); err != nil {
		return err
	}
	home, err := config.Home()
	if err != nil {
		return err
	}
	if err := webaccess.Setup(home, cfg.Web, username, []byte(password)); err != nil {
		return err
	}
	return saveWeb(cfg, path)
}

func (s *ConfigService) DisableWebAccess() error {
	cfg, path, err := loadConfig()
	if err != nil {
		return err
	}
	cfg.Web.Enabled = false
	return saveWeb(cfg, path)
}

func saveWeb(cfg *config.Config, path string) error {
	if err := cfg.Save(path); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(path), "lola.sock")); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	resp, err := roundTrip(protocol.Request{Cmd: "reload"}, longTimeout)
	if err != nil {
		return fmt.Errorf("saved settings but could not reload, restart the daemon: %w", err)
	}
	if !resp.OK {
		return errors.New(resp.Error)
	}
	return nil
}
