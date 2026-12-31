package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
	"github.com/sushidev-team/lola/internal/config"
	"github.com/sushidev-team/lola/internal/protocol"
	"github.com/sushidev-team/lola/internal/tui"
	"github.com/sushidev-team/lola/internal/webaccess"
)

func webCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "web", Short: "Manage the daemon's HTTPS desktop interface"}
	var user, bind, cert, key string
	var port int
	enable := &cobra.Command{
		Use: "enable", Short: "Enable owner access or replace the username and password", Args: cobra.NoArgs,
		Long: `Enable the desktop UI over HTTPS. This grants access to your projects and
interactive shells. Use a trusted network and a unique password. Enter it
at the hidden prompt or supply one line on stdin. The default listener is
loopback only. To allow LAN access specify the private IP of this machine.`,
	}
	enable.Flags().StringVar(&user, "user", "lola", "owner username")
	enable.Flags().StringVar(&bind, "bind", "127.0.0.1", "loopback or private IP of this machine")
	enable.Flags().IntVar(&port, "port", config.DefaultWebPort, "HTTPS port")
	enable.Flags().StringVar(&cert, "cert", "", "TLS certificate chain (defaults to a local self-signed certificate)")
	enable.Flags().StringVar(&key, "key", "", "TLS private key for --cert")
	enable.MarkFlagsRequiredTogether("cert", "key")
	disable := &cobra.Command{Use: "disable", Short: "Close web access and sign out all browsers", Args: cobra.NoArgs}
	status := &cobra.Command{Use: "status", Short: "Show the configured web address and certificate fingerprint", Args: cobra.NoArgs}
	run := func(c *cobra.Command, _ []string) error {
		home, err := config.Home()
		if err != nil {
			return err
		}
		path, err := config.DefaultPath()
		if err != nil {
			return err
		}
		cfg, err := config.Load(path)
		if err != nil {
			return err
		}
		out := c.OutOrStdout()
		_, statErr := os.Stat(path)
		if c == enable {
			// A headless host may configure the owner login before first launch.
			// Match the desktop setup wizard without changing existing defaults.
			if errors.Is(statErr, os.ErrNotExist) {
				cfg.Defaults.GlobalCap, cfg.Defaults.ConcurrencyCap = 4, 2
			}
			if cert != "" {
				if cert, err = filepath.Abs(cert); err != nil {
					return err
				}
				if key, err = filepath.Abs(key); err != nil {
					return err
				}
			}
			cfg.Web = config.WebConfig{Enabled: true, Bind: bind, Port: port, Cert: cert, Key: key}
			if err := cfg.Validate(); err != nil {
				return err
			}
			password, err := webPassword(c.InOrStdin(), c.ErrOrStderr())
			if err != nil {
				return err
			}
			defer clear(password)
			if err := webaccess.Setup(home, cfg.Web, user, password); err != nil {
				return err
			}
		}
		if c == disable {
			if errors.Is(statErr, os.ErrNotExist) {
				fmt.Fprintln(out, "Web access disabled.")
				return nil
			}
			cfg.Web = config.WebConfig{}
		}
		if c != status {
			if err := cfg.Save(path); err != nil {
				return err
			}
			if _, err := os.Stat(filepath.Join(home, "lola.sock")); !errors.Is(err, os.ErrNotExist) {
				resp, err := tui.RequestResponse(protocol.Request{Cmd: "reload"})
				if err != nil {
					return fmt.Errorf("saved settings but could not reload, restart the daemon: %w", err)
				}
				if !resp.OK {
					return fmt.Errorf("saved settings but reload failed: %s", resp.Error)
				}
			} else if cfg.Web.Enabled {
				fmt.Fprintln(out, "Web access will start with the daemon.")
			}
		}
		if !cfg.Web.Enabled {
			fmt.Fprintln(out, "Web access disabled.")
			return nil
		}
		id, err := webaccess.Load(home, cfg.Web)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "https://%s  (user %s)\nCertificate SHA-256  %s\n", id.Host(), id.User(), id.Fingerprint())
		if cfg.Web.Cert == "" {
			fmt.Fprintln(out, "Compare this fingerprint on the other device before trusting the self-signed certificate.")
		}
		return nil
	}
	for _, sub := range []*cobra.Command{enable, disable, status} {
		sub.RunE = run
		cmd.AddCommand(sub)
	}
	return cmd
}

func webPassword(in io.Reader, out io.Writer) ([]byte, error) {
	if fd, ok := stdinTerminal(); ok && in == os.Stdin {
		fmt.Fprint(out, "Web password (at least 15 characters): ")
		first, err := readSecret(fd)
		fmt.Fprintln(out)
		if err != nil {
			return nil, err
		}
		fmt.Fprint(out, "Confirm password: ")
		second, err := readSecret(fd)
		fmt.Fprintln(out)
		defer clear(second)
		if err != nil {
			return nil, err
		}
		if !bytes.Equal(first, second) {
			clear(first)
			return nil, errors.New("passwords do not match")
		}
		return first, nil
	}
	b, err := io.ReadAll(io.LimitReader(in, 1027))
	if err != nil {
		return nil, err
	}
	b = bytes.TrimSuffix(bytes.TrimSuffix(b, []byte("\n")), []byte("\r"))
	if bytes.ContainsAny(b, "\r\n") {
		return nil, errors.New("supply exactly one password line")
	}
	return b, nil
}
