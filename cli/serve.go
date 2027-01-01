package cli

import (
	"os/signal"
	"strings"
	"syscall"

	"github.com/katbyte/cross-check-auth/lib/gate"
	"github.com/katbyte/go-kt/clog"
	"github.com/katbyte/go-kt/httpd"
	"github.com/sirupsen/logrus"
	"github.com/spf13/cobra"
)

// serveCmd is the command a proxy asks, from the settings f once load has filled the ones not typed.
func serveCmd(f *FlagData, load func() error) *cobra.Command {
	return &cobra.Command{
		Use:   "serve",
		Short: "Answer a proxy's question about each request",
		Long: `Answers a reverse proxy that asks, before it passes a request to the server, whether
it may: Traefik's forwardAuth, nginx's auth_request, Caddy's forward_auth. A request whose key
the server accepts is answered 200, and one with no key or a key the server refuses 401. The
key is tried on the server named by --server, which is the server's own address and not the
public one.

Nearly every request is answered from memory. An accepted key is remembered for --remember,
which is how long a key taken away keeps working, and a refused one for --remember-refused.
An address that sends --tries refused keys in a minute has its next unknown key refused
without the server being asked. A server that cannot be asked is a refusal, unless
--pass-when-unreachable says to pass.

--watch passes every request and logs what would have been refused, for seeing what a rule
would break before it is enforced.

Each decision is one line on standard output: pass, refuse or would refuse, why, where the
key was found, and never the key. A pass is answered with X-Cross-Check-Auth-User, the name of
whoever is signed in, and X-Cross-Check-Auth-User-From: key when the server gave the name for
this request's key, memory when the request named nobody and the name is the one last
confirmed for its address.

The paths command lists the paths that need no key, such as the sign-in call. Every setting
is also an environment variable, CROSS_CHECK_AUTH_SERVER for --server.`,
		Args:          cobra.NoArgs,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cmd.SilenceUsage = true
			// the settings say how much is logged, so they are filled before the first line is
			if err := load(); err != nil {
				return err
			}
			started()

			options, err := f.options()
			if err != nil {
				return err
			}

			// the decisions are what the program is for, so they go to standard output whatever --log says of the rest
			options.Decisions = clog.NewWithOutput(cmd.OutOrStdout())
			options.Decisions.SetLevel(logrus.InfoLevel)

			ctx, stop := signal.NotifyContext(cmd.Context(), syscall.SIGINT, syscall.SIGTERM)
			defer stop()

			ln, err := httpd.Listen(ctx, f.Listen)
			if err != nil {
				return err
			}

			// the address is logged; it was refused earlier if it held a name and password
			clog.Log.Infof("answering on %s for the %s server at %s", ln.Addr(), options.Kind.Name(), f.Server)
			if f.Watch {
				clog.Log.Warn("watching only: every request is passed, and what would have been refused is logged")
			}
			if needed := f.closedThoughNeeded(); len(needed) > 0 {
				clog.Log.Warnf("--close names %s: an app asks for those paths with no key, so expect it to stop working there", strings.Join(needed, ", "))
			}
			if f.PassWhenUnreachable {
				clog.Log.Warn("a request is passed when the server cannot be asked about its key: --pass-when-unreachable")
			}

			asked := gate.New(options)

			// who is signed in where is written to --state now and then, and a last time on the way out
			kept := make(chan struct{})
			go func() {
				defer close(kept)
				asked.Keep(ctx)
			}()

			err = httpd.Serve(ctx, ln, asked.Handler())
			stop()
			<-kept

			return err
		},
	}
}
