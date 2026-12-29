// Package cli implements the cross-check-auth command line interface: the cobra commands, flag and config handling, and the server a proxy asks.
package cli

import (
	"fmt"
	"slices"
	"strings"

	"github.com/katbyte/cross-check-auth/lib/plugins"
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
		Use:   "cross-check-auth [command]",
		Short: "cross-check-auth has a server check the key on a request before a proxy passes it on",
		Long: `A reverse proxy asks cross-check-auth before it passes a request to a server. It takes
the key off the request and tries it on a part of the same server that does check keys, so a
path the server answers without checking is checked all the same. It holds no users and no
keys of its own, and needs no administrator's key: only the user's.
Complete documentation is available at https://github.com/katbyte/cross-check-auth`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, _ = fmt.Fprintln(cmd.OutOrStdout(), "Run \"cross-check-auth help\" for more information about available cross-check-auth commands.")
			return nil
		},
	}

	f, load := configureFlags(root, settingsFrom)

	root.AddCommand(&cobra.Command{
		Use:           "version",
		Short:         "Print the version number of cross-check-auth",
		Long:          `Print the version number of cross-check-auth`,
		Args:          cobra.NoArgs,
		SilenceErrors: true,
		Run: func(cmd *cobra.Command, _ []string) {
			_, _ = fmt.Fprintln(cmd.OutOrStdout(), "cross-check-auth "+versionSaid())
		},
	})

	root.AddCommand(&cobra.Command{
		Use:   "paths",
		Short: "List the paths a kind of server treats in a way of its own",
		Long: `Lists, for the kind of server --kind names, the paths it answers without checking the key,
which are the ones a proxy must send past cross-check-auth, and the paths that carry no key by
their nature, which cross-check-auth passes without one. Each comes with why.`,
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

// listed is a kind's paths as the paths command prints them: those the server does not check, those an app in use asks for bare, then those
// that need no key, each under its reason. A list with nothing in it is left out.
func listed(kind plugins.Plugin) string {
	var out strings.Builder

	// the methods are a column as wide as the longest of them
	width := 0
	for _, p := range kind.Paths() {
		width = max(width, len(strings.Join(p.Methods, ", ")))
	}

	for _, part := range []struct {
		title string
		holds func(plugins.Path) bool
	}{
		{"Paths the " + kind.Name() + " server answers without checking the key. Send these past cross-check-auth:", func(p plugins.Path) bool { return !p.Open && !p.Bypass }},
		{"Paths an app asks for with no key while it is in use. cross-check-auth passes these without one only from an address a key was accepted from a little while before:", func(p plugins.Path) bool { return p.Bypass }},
		{"Paths that carry no key by their nature. cross-check-auth passes these without one:", func(p plugins.Path) bool { return p.Open }},
	} {
		if !slices.ContainsFunc(kind.Paths(), part.holds) {
			continue
		}
		out.WriteString(part.title + "\n")

		why := ""
		for _, p := range kind.Paths() {
			if !part.holds(p) {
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
