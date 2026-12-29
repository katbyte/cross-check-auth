//go:build acceptance

// Package acceptance_test runs cross-check-auth against a real server, behind a real Traefik, and checks that what a viewer gets through
// the proxy is what the program is for: the keys the server gave out pass, everything else is refused, and the paths the server answers without
// a key are among what is refused. The unit tests answer in a server's place with what was measured of one; these are where a real one gets to
// answer otherwise.
//
// The server and the proxy are the ones .scripts/testenv.sh up starts, named by the variables it prints. The suite runs the program itself, at
// the address that proxy asks, with the settings each test needs.
//
//	make testacc          # start the server and the proxy, run the suite, remove them
//	make testacc-emby     # the same for one kind of server
//
// With no server named every test skips.
package acceptance_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestMain(m *testing.M) { os.Exit(run(m)) }

// run builds the program once for the whole suite, when there is a server to test it against, and then runs the tests.
func run(m *testing.M) int {
	if kind == "" {
		return m.Run()
	}

	dir, err := os.MkdirTemp("", "cross-check-auth-acceptance-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)

		return 1
	}
	defer func() { _ = os.RemoveAll(dir) }()

	program = filepath.Join(dir, "cross-check-auth")

	//nolint:noctx // the Go tool, building this source: nothing to give up on it for
	if out, err := exec.Command("go", "build", "-o", program, "..").CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "building the program: %v\n%s", err, out)

		return 1
	}

	return m.Run()
}
