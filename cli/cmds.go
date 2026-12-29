// Package cli implements the crosscheckauth command line interface: the cobra commands, flag and config handling, and the server a proxy asks.
package cli

import (
	"fmt"
	"strings"

	"github.com/katbyte/crosscheckauth/lib/kinds"
	"github.com/katbyte/go-kt/clog"
	"github.com/katbyte/go-kt/version"
	"github.com/spf13/cobra"
)

// versionSaid is the version the program gives of itself: a release's tag and the commit it was built from, or for a local build, how far past
// the tag it is and at which commit, which names the commit already.
func versionSaid() string {
	if version.GitCommit == "" || strings.Contains(version.Version, version.GitCommit) {
		return version.Version
	}

	return version.Version + " (" + version.GitCommit + ")"
}

// started logs which version is running, first thing, so a log says what wrote it.
func started() {
	clog.Log.Infof("starting %s %s", toolName, versionSaid())
}

func Make() *cobra.Command {
	root := &cobra.Command{
		Use:   "crosscheckauth [command]",
		Short: "crosscheckauth has a media server check the key on a request before a proxy passes it on",
		Long: `A reverse proxy asks crosscheckauth before it passes a request to a media server. It takes
the key off the request and tries it on a part of the same server that does check keys, so a
path the server answers without checking is checked all the same. It holds no users and no
keys of its own, and needs no administrator's key: only the viewer's.
Complete documentation is available at https://github.com/katbyte/crosscheckauth`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, _ = fmt.Fprintln(cmd.OutOrStdout(), "Run \"crosscheckauth help\" for more information about available crosscheckauth commands.")
			return nil
		},
	}

	f, load := configureFlags(root, settingsFrom)

	root.AddCommand(&cobra.Command{
		Use:           "version",
		Short:         "Print the version number of crosscheckauth",
		Long:          `Print the version number of crosscheckauth`,
		Args:          cobra.NoArgs,
		SilenceErrors: true,
		Run: func(cmd *cobra.Command, _ []string) {
			_, _ = fmt.Fprintln(cmd.OutOrStdout(), "crosscheckauth "+versionSaid())
		},
	})

	root.AddCommand(&cobra.Command{
		Use:   "paths",
		Short: "List the paths a kind of server treats in a way of its own",
		Long: `Lists, for the kind of server --kind names, the paths it answers without checking the key,
which are the ones a proxy must send past crosscheckauth, and the paths that carry no key by
their nature, which crosscheckauth passes without one. Each comes with why.`,
		Args:          cobra.NoArgs,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cmd.SilenceUsage = true
			if err := load(); err != nil {
				return err
			}

			kind, err := f.listing()
			if err != nil {
				return err
			}

			_, err = fmt.Fprint(cmd.OutOrStdout(), listed(kind))

			return err
		},
	})

	root.AddCommand(serveCmd(f, load))

	return root
}

// listed is a kind's paths as the paths command prints them: those the server does not check, then those that need no key, each under its reason.
func listed(kind kinds.Kind) string {
	var out strings.Builder

	for _, part := range []struct {
		open  bool
		title string
	}{
		{false, "Paths the " + kind.Name() + " server answers without checking the key. Send these past crosscheckauth:"},
		{true, "Paths that carry no key by their nature. crosscheckauth passes these without one:"},
	} {
		out.WriteString(part.title + "\n")

		// the methods are a column as wide as the longest of them
		width := 0
		for _, p := range kind.Paths() {
			width = max(width, len(strings.Join(p.Methods, ", ")))
		}

		why := ""
		for _, p := range kind.Paths() {
			if p.Open != part.open {
				continue
			}
			if p.Why != why {
				why = p.Why
				out.WriteString("\n  " + why + "\n")
			}

			methods := "any method"
			if len(p.Methods) > 0 {
				methods = strings.Join(p.Methods, ", ")
			}
			fmt.Fprintf(&out, "    %-*s  %s\n", width, methods, p.Template)
		}
		out.WriteString("\n")
	}

	return strings.TrimSuffix(out.String(), "\n")
}
