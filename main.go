// Package main implements cross-check-auth, which a reverse proxy asks before it passes a request to a server: it has the server itself judge
// the key on the request, so a path the server answers without checking is checked all the same.
package main

import (
	"os"

	"github.com/gookit/color"
	"github.com/katbyte/cross-check-auth/cli"
	"github.com/katbyte/go-kt/clog"
)

func main() {
	// how much is logged is a setting: making the command reads CROSS_CHECK_AUTH_LOG, and a command that reads its settings --log and the file
	if err := cli.Make().Execute(); err != nil {
		clog.Log.Error(color.Sprintf("<red>cross-check-auth:</> %v", err))

		os.Exit(1)
	}

	os.Exit(0)
}
