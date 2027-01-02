package cli

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"time"

	"github.com/katbyte/go-kt/httpd"
	"github.com/spf13/cobra"
)

// healthWait is how long the running program has to answer its health check.
const healthWait = 2 * time.Second

// healthCmd asks the program already running whether it is up, from the same settings it was started with. It is what a container's health check
// runs, since the image holds this program and nothing else to ask with.
func healthCmd(f *FlagData, load func() error) *cobra.Command {
	return &cobra.Command{
		Use:   "health",
		Short: "Ask the cross-check-auth already running whether it is up",
		Long: `Asks the cross-check-auth answering on --listen for its health check, and fails when it
gets no answer. It prints nothing when all is well. The container image's health check runs it,
so it follows CROSS_CHECK_AUTH_LISTEN without being told.`,
		Args:          cobra.NoArgs,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cmd.SilenceUsage = true
			if err := load(); err != nil {
				return err
			}

			return answering(cmd.Context(), f.Listen)
		},
	}
}

// answering asks the program listening on listen for its health check, and is an error when it is not up. An address that names no host, or
// every host, is asked on this machine.
func answering(ctx context.Context, listen string) error {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return fmt.Errorf("--listen (%s) is not an address that can be asked: %w", envName("listen"), err)
	}

	if host == "" {
		host = "127.0.0.1"
	} else if every, err := netip.ParseAddr(host); err == nil && every.IsUnspecified() {
		host = "127.0.0.1"
		if every.Is6() {
			host = "::1"
		}
	}

	ctx, cancel := context.WithTimeout(ctx, healthWait)
	defer cancel()

	at := net.JoinHostPort(host, port)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+at+httpd.HealthPath, http.NoBody)
	if err != nil {
		return fmt.Errorf("asking %s: %w", at, err)
	}

	// a transport of its own, so a proxy named in the environment is not asked in its place
	resp, err := (&http.Client{Transport: &http.Transport{}}).Do(req)
	if err != nil {
		return fmt.Errorf("nothing answered on %s: %w", at, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %d %s to its health check", at, resp.StatusCode, http.StatusText(resp.StatusCode))
	}

	return nil
}
