package config

import (
	"errors"
	"net/netip"
	"path/filepath"
)

// WebConfig is an independent, single-owner browser listener. No phone or
// hub credential is accepted here. The password verifier lives outside TOML.
type WebConfig struct {
	Enabled bool   `toml:"enabled"`
	Bind    string `toml:"bind,omitempty"`
	Port    int    `toml:"port,omitempty"`
	Cert    string `toml:"cert,omitempty"`
	Key     string `toml:"key,omitempty"`
}

const DefaultWebPort = 7718

func (w WebConfig) Address() (netip.AddrPort, error) {
	if w.Bind == "" {
		w.Bind = "127.0.0.1"
	}
	ip, err := netip.ParseAddr(w.Bind)
	if err != nil || ip.Zone() != "" || ip.Is4In6() || (!ip.IsPrivate() && !ip.IsLoopback()) {
		return netip.AddrPort{}, errors.New("web.bind must be a specific loopback or private LAN IP address")
	}
	if w.Port == 0 {
		w.Port = DefaultWebPort
	}
	if w.Port < 1 || w.Port > 65535 {
		return netip.AddrPort{}, errors.New("web.port must be between 1 and 65535")
	}
	if (w.Cert != "" || w.Key != "") && (!filepath.IsAbs(w.Cert) || !filepath.IsAbs(w.Key)) {
		return netip.AddrPort{}, errors.New("web.cert and web.key must both be absolute paths")
	}
	return netip.AddrPortFrom(ip, uint16(w.Port)), nil
}

func (w WebConfig) file() *WebConfig {
	if w == (WebConfig{}) {
		return nil
	}
	return &w
}

func resolveWeb(w *WebConfig) WebConfig {
	if w == nil {
		return WebConfig{}
	}
	return *w
}
