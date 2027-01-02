//go:build acceptance

package acceptance_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// What .scripts/testenv.sh up prints: the kind of server and where it is, an administrator's key for it, the viewer it made, the proxy in front
// of it, where that proxy asks cross-check-auth, and the containers the two run in.
var (
	kind           = os.Getenv("CROSS_CHECK_AUTH_TEST_KIND")
	server         = os.Getenv("CROSS_CHECK_AUTH_TEST_SERVER")
	adminKey       = os.Getenv("CROSS_CHECK_AUTH_TEST_TOKEN")
	viewer         = os.Getenv("CROSS_CHECK_AUTH_TEST_VIEWER")
	password       = os.Getenv("CROSS_CHECK_AUTH_TEST_PASSWORD")
	proxy          = os.Getenv("CROSS_CHECK_AUTH_TEST_PROXY")
	listen         = os.Getenv("CROSS_CHECK_AUTH_TEST_LISTEN")
	container      = os.Getenv("CROSS_CHECK_AUTH_TEST_CONTAINER")
	proxyContainer = os.Getenv("CROSS_CHECK_AUTH_TEST_PROXY_CONTAINER")
)

// strict runs every test with --strict, so the whole suite is run both ways: make testacc does one after the other.
var strict = os.Getenv("CROSS_CHECK_AUTH_TEST_STRICT") == "true"

// madeUp is a key shaped like a real one that no server gave out.
const madeUp = "0123456789abcdef0123456789abcdef"

// served is what differs between the kinds of server under test: how each is asked, and where each reads a key.
type served struct {
	// api is what an app puts in front of a path of the API
	api string
	// param is the name a key goes under in an address, and header where it goes as a header: its name, and what goes around the key
	param, header, before, after string
	// anyCase is whether the server reads that name in any case
	anyCase bool
	// signIn is the header an app says who it is in, and scheme how that header starts, for a kind whose apps say so
	signIn, scheme string
	// cookie is the name the web app keeps its key under in a cookie, for a kind whose web app does
	cookie string
	// list is a path of the API that needs a key. named is an address that answers a key with the name of what the server holds, and thing that name
	list, named, thing string
	// cheap is a path of the API that needs a key and is quick to answer
	cheap string
	// page is a page of the web app and file one of its files, which no other test asks for. Both need no key
	page, file string
	// public is what an app asks before sign-in to learn about the server
	public string
	// bypass is what an app in use asks for with no key: a method and an address, then a header's name and value for one that takes a header
	bypass [][4]string
	// play is what an app asks with its key before it plays the item those bypasses belong to, for a kind that passes a player only what its
	// address asked to play. unplayed is a player's path for an item nobody asked to play
	play, unplayed string
	// optional is what a setup can do without, which --strict closes: a method and a path, one for each reason the kind gives
	optional [][2]string
	// ping is the paths of the rule named ping, which is among those
	ping []string
	// spellings is how many ways of writing an unchecked path the server has to be seen to read as the same place
	spellings int
}

var kindsServed = map[string]served{
	"emby":           {api: "/emby", param: "api_key", anyCase: true, header: "X-Emby-Token", signIn: "X-Emby-Authorization", scheme: "Emby", list: "/emby/Items", named: "/emby/Items?Recursive=true&IncludeItemTypes=Movie", thing: "Alien", cheap: "/emby/Items/Counts", page: "/web/index.html", file: "/web/manifest.json", public: "/emby/system/info/public", bypass: [][4]string{{"GET", "/emby/videos/1/hls1/main/0.ts"}, {"GET", "/emby/videos/1/mediasource_1/Subtitles/2/Stream.vtt"}}, play: "/emby/Items/1/PlaybackInfo", unplayed: "/emby/videos/2/hls1/main/0.ts", optional: [][2]string{{"POST", "/emby/Users/ForgotPassword"}, {"GET", "/emby/Connect/Exchange"}, {"GET", "/emby/System/Ping"}, {"OPTIONS", "/emby/Items"}}, ping: []string{"/emby/System/Ping"}, spellings: 5},
	"jellyfin":       {param: "ApiKey", anyCase: true, header: "Authorization", before: `MediaBrowser Token="`, after: `"`, signIn: "Authorization", scheme: "MediaBrowser", list: "/Items", named: "/Items?Recursive=true&IncludeItemTypes=Movie", thing: "Alien", cheap: "/Items/Counts", page: "/web/index.html", file: "/web/manifest.json", public: "/system/info/public", bypass: [][4]string{{"GET", "/web/ConfigurationPage"}}, optional: [][2]string{{"POST", "/Users/ForgotPassword"}, {"GET", "/QuickConnect/Connect"}, {"GET", "/System/Ping"}, {"GET", "/health"}, {"OPTIONS", "/Items"}}, ping: []string{"/System/Ping", "/health"}, spellings: 5},
	"audiobookshelf": {param: "token", header: "Authorization", before: "Bearer ", cookie: "access_token", list: "/api/libraries", named: "/api/libraries", thing: "Books", cheap: "/api/me", page: "/audiobookshelf/login", file: "/audiobookshelf/manifest.webmanifest", public: "/status", bypass: [][4]string{{"GET", "/api/items/none/cover"}, {"GET", "/api/authors/none/image"}, {"GET", "/public/session/none/track/1"}, {"GET", "/hls/none/output-0.ts"}, {"GET", "/audiobookshelf/socket.io/?EIO=4&transport=polling"}, {"POST", "/logout"}, {"POST", "/audiobookshelf/internal-api/logout"}, {"POST", "/audiobookshelf/library", "Next-Action", "none"}}, optional: [][2]string{{"GET", "/auth/openid"}, {"GET", "/audiobookshelf/share/none"}, {"GET", "/public/share/none"}, {"GET", "/feed/none"}, {"GET", "/ping"}, {"GET", "/healthcheck"}, {"OPTIONS", "/api/libraries"}}, ping: []string{"/ping", "/healthcheck"}, spellings: 3},
}

// as is how the server under test is asked.
func as(t *testing.T) served {
	t.Helper()

	of, known := kindsServed[kind]
	if !known {
		t.Fatalf("CROSS_CHECK_AUTH_TEST_KIND is %q: the suite knows emby, jellyfin and audiobookshelf", kind)
	}

	return of
}

// withKey is a key as a header, name then value, where the server reads one.
func (s served) withKey(key string) []string {
	return []string{s.header, s.before + key + s.after}
}

// inAddress is an address with a key in it, where the server reads one.
func (s served) inAddress(address, key string) string {
	return with(address, s.param+"="+key)
}

// with is an address with one more parameter on it.
func with(address, param string) string {
	if strings.Contains(address, "?") {
		return address + "&" + param
	}

	return address + "?" + param
}

// live skips a test when no server is named.
func live(t *testing.T) {
	t.Helper()

	if kind == "" || server == "" || adminKey == "" || proxy == "" || listen == "" {
		t.Skip("no server to test against: run make testacc, or set the variables .scripts/testenv.sh up prints")
	}
}

// program is the path of the program, which TestMain builds from this source before the first test.
var program string

// buffer is what a running program writes, read while it runs.
type buffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *buffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.Write(p)
}

func (b *buffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.String()
}

// running is the program while a test has it up.
type running struct {
	// decisions is its standard output, one decision a line, and log what it says of itself
	decisions *buffer
	log       *buffer
}

// gate runs the program where the proxy asks it, with these settings beside the server's, until the test ends. A decision line that held a
// key the suite used would fail the test, whichever test it was.
func gate(t *testing.T, settings ...string) *running {
	t.Helper()

	r := &running{decisions: &buffer{}, log: &buffer{}}

	args := []string{"serve", "--kind", kind, "--server", server, "--listen", listen, "--log", "info"}
	if strict {
		args = append(args, "--strict")
	}

	args = append(args, settings...)
	cmd := exec.CommandContext(t.Context(), program, args...) //nolint:gosec // G204: the program under test, with the settings a test gives it
	cmd.Stdout, cmd.Stderr = r.decisions, r.log
	// nothing of whoever runs the suite reaches the program: no settings file of theirs, and no variable
	cmd.Env = []string{"HOME=" + t.TempDir(), "PATH=" + os.Getenv("PATH")}
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 5 * time.Second

	if err := cmd.Start(); err != nil {
		t.Fatalf("starting the program: %v", err)
	}

	t.Cleanup(func() {
		_ = cmd.Process.Signal(os.Interrupt)
		_ = cmd.Wait()

		for _, key := range used() {
			if strings.Contains(r.decisions.String(), key) || strings.Contains(r.log.String(), key) {
				t.Error("the program wrote a key in what it logged")
			}
		}

		if t.Failed() {
			t.Logf("the program's decisions:\n%s\nits log:\n%s", r.decisions.String(), r.log.String())
		}
	})

	for range 100 {
		if got, err := request(t, "http://"+listen, http.MethodGet, "/healthz", ""); err == nil && got.status == http.StatusOK {
			return r
		}
		time.Sleep(50 * time.Millisecond)
	}

	t.Fatalf("the program did not answer its health check in five seconds:\n%s", r.log.String())

	return nil
}

// keys is every key the suite has been given, to look for in what the program logs.
var keys struct {
	mu   sync.Mutex
	seen []string
}

func used() []string {
	keys.mu.Lock()
	defer keys.mu.Unlock()

	return append([]string{adminKey, madeUp}, keys.seen...)
}

// answer is what came back for one request.
type answer struct {
	status int
	header http.Header
	body   string
}

// request sends one request and reads its answer. The address is put on the wire exactly as written, since several tests are about how a path
// is spelled, and a client would tidy it. Headers are name, value pairs.
func request(t *testing.T, base, method, address, body string, headers ...string) (answer, error) {
	t.Helper()

	at, err := url.Parse(base)
	if err != nil {
		t.Fatalf("the address %q: %v", base, err)
	}

	conn, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(t.Context(), "tcp", at.Host)
	if err != nil {
		return answer{}, err
	}
	defer func() { _ = conn.Close() }()

	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))

	var out strings.Builder
	out.WriteString(method + " " + address + " HTTP/1.1\r\nHost: " + at.Host + "\r\nConnection: close\r\nUser-Agent: cross-check-auth-acceptance\r\n")
	for i := 0; i+1 < len(headers); i += 2 {
		out.WriteString(headers[i] + ": " + headers[i+1] + "\r\n")
	}
	if body != "" {
		out.WriteString("Content-Type: application/json\r\nContent-Length: " + strconv.Itoa(len(body)) + "\r\n")
	}
	out.WriteString("\r\n" + body)

	if _, err := io.WriteString(conn, out.String()); err != nil {
		return answer{}, err
	}

	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		return answer{}, err
	}
	defer func() { _ = resp.Body.Close() }()

	read, err := io.ReadAll(resp.Body)
	if err != nil {
		return answer{}, err
	}

	return answer{status: resp.StatusCode, header: resp.Header, body: string(read)}, nil
}

// ask is request for a test that cannot go on without an answer.
func ask(t *testing.T, base, method, address string, headers ...string) answer {
	t.Helper()

	got, err := request(t, base, method, address, "", headers...)
	if err != nil {
		t.Fatalf("%s %s%s: %v", method, base, redacted(address), err)
	}

	return got
}

// redacted is an address fit to print: with no key in it.
func redacted(address string) string {
	for _, key := range used() {
		address = strings.ReplaceAll(address, key, "KEY")
	}

	return address
}

// identity is what an app says of itself when it signs in, as an app for this kind of server writes it.
func identity(t *testing.T, device string) string {
	t.Helper()

	return as(t).scheme + ` Client="cross-check-auth acceptance", Device="` + device + `", DeviceId="` + device + `", Version="1.0"`
}

// signIn signs a user in on a device at base, the proxy or the server itself, and gives back the key the server hands out.
func signIn(t *testing.T, base, user, device string) string {
	t.Helper()

	// Audiobookshelf asks for a name and a password and nothing of the device, and answers an app that says it wants its keys in the answer
	path, said, headers := as(t).api+"/Users/AuthenticateByName", map[string]string{"Username": user, "Pw": password}, []string{as(t).signIn, identity(t, device)}
	if kind == "audiobookshelf" {
		path, said, headers = "/login", map[string]string{"username": user, "password": password}, []string{"X-Return-Tokens", "true"}
	}

	body, err := json.Marshal(said)
	if err != nil {
		t.Fatal(err)
	}

	got, err := request(t, base, http.MethodPost, path, string(body), headers...)
	if err != nil || got.status != http.StatusOK {
		t.Fatalf("signing %s in at %s: %d %s (%v)", user, base, got.status, got.body, err)
	}

	var signed struct {
		AccessToken string
		User        struct {
			AccessToken string `json:"accessToken"`
		} `json:"user"`
	}
	if err := json.Unmarshal([]byte(got.body), &signed); err != nil || signed.AccessToken+signed.User.AccessToken == "" {
		t.Fatalf("signing %s in at %s gave no key: %v", user, base, err)
	}

	return seen(signed.AccessToken + signed.User.AccessToken)
}

// seen notes a key the suite was given, to look for in what the program logs, and gives it back.
func seen(key string) string {
	keys.mu.Lock()
	defer keys.mu.Unlock()

	keys.seen = append(keys.seen, key)

	return key
}

// asAdmin asks the server itself, not through the proxy, with the administrator's key, and reads its answer into into.
func asAdmin(t *testing.T, address string, into any) {
	t.Helper()

	got := ask(t, server, http.MethodGet, address, as(t).withKey(adminKey)...)
	if got.status != http.StatusOK {
		t.Fatalf("asking the server for %s: %d %s", address, got.status, got.body)
	}
	if err := json.Unmarshal([]byte(got.body), into); err != nil {
		t.Fatalf("reading the server's answer for %s: %v", address, err)
	}
}

// film is the one film the server holds: its id, the id of its one file, and which of that file's streams is the subtitle beside it.
func film(t *testing.T) (id, source string, subtitle int) {
	t.Helper()

	var found struct {
		Items []struct {
			ID           string `json:"Id"`
			MediaSources []struct {
				ID           string `json:"Id"`
				MediaStreams []struct {
					Type  string
					Index int
				}
			}
		}
	}
	asAdmin(t, "/Items?Recursive=true&IncludeItemTypes=Movie&Fields=MediaSources", &found)

	if len(found.Items) != 1 || len(found.Items[0].MediaSources) != 1 {
		t.Fatalf("the server holds %d films, want the one .scripts/testenv.sh lays out", len(found.Items))
	}

	for _, stream := range found.Items[0].MediaSources[0].MediaStreams {
		if stream.Type == "Subtitle" {
			return found.Items[0].ID, found.Items[0].MediaSources[0].ID, stream.Index
		}
	}

	t.Fatal("the film has no subtitle: .scripts/testenv.sh lays one out beside it")

	return "", "", 0
}

// subtitleText is a line of the subtitle .scripts/testenv.sh lays out, to tell the subtitle itself from any other answer.
const subtitleText = "In space no one can hear you scream."

// unchecked is the addresses the server under test answers without checking the key, for the one film it holds: one for each path its
// plug-in's README names that can be asked for without a tuner.
func unchecked(t *testing.T) []string {
	t.Helper()

	if kind == "audiobookshelf" {
		return playing(t)
	}

	id, source, subtitle := film(t)
	index := strconv.Itoa(subtitle)

	if kind == "jellyfin" {
		return []string{
			"/Videos/" + id + "/" + source + "/Subtitles/" + index + "/Stream.srt",
			"/Videos/" + id + "/" + source + "/Subtitles/" + index + "/0/Stream.srt",
			"/Videos/" + id + "/stream",
			"/Videos/" + id + "/stream.mkv",
			"/Audio/" + id + "/stream",
			"/Audio/" + id + "/stream.mp3",
		}
	}

	return []string{
		"/Videos/" + id + "/" + source + "/Subtitles/" + index + "/Stream.srt",
		"/Videos/" + id + "/" + source + "/Subtitles/" + index + "/0/Stream.srt",
		"/Items/" + id + "/" + source + "/Subtitles/" + index + "/Stream.srt",
		"/Items/" + id + "/" + source + "/Subtitles/" + index + "/0/Stream.srt",
	}
}

// book is the one audiobook the Audiobookshelf under test holds: its id.
func book(t *testing.T) string {
	t.Helper()

	var libraries struct {
		Libraries []struct {
			ID string `json:"id"`
		} `json:"libraries"`
	}
	asAdmin(t, "/api/libraries", &libraries)

	if len(libraries.Libraries) != 1 {
		t.Fatalf("the server holds %d libraries, want the one .scripts/testenv.sh makes", len(libraries.Libraries))
	}

	var items struct {
		Results []struct {
			ID string `json:"id"`
		} `json:"results"`
	}
	asAdmin(t, "/api/libraries/"+libraries.Libraries[0].ID+"/items", &items)

	if len(items.Results) != 1 {
		t.Fatalf("the server holds %d books, want the one .scripts/testenv.sh lays out", len(items.Results))
	}

	return items.Results[0].ID
}

// started is the addresses playing gave the first time, since each time it asks the server starts two more sessions.
var started []string

// playing is the addresses Audiobookshelf answers without checking the key: the book's cover, and the book itself while someone is playing it,
// whole and cut into pieces. The administrator starts playing it both ways, asked of the server itself.
func playing(t *testing.T) []string {
	t.Helper()

	if started != nil {
		return started
	}

	id := book(t)

	play := func(how string) string {
		got, err := request(t, server, http.MethodPost, "/api/items/"+id+"/play", `{"deviceInfo":{"clientName":"cross-check-auth acceptance"},"mediaPlayer":"html5",`+how+`}`, as(t).withKey(adminKey)...)
		if err != nil || got.status != http.StatusOK {
			t.Fatalf("starting to play the book: %d %s (%v)", got.status, got.body, err)
		}

		var session struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal([]byte(got.body), &session); err != nil || session.ID == "" {
			t.Fatalf("starting to play the book gave no session: %v", err)
		}

		return session.ID
	}

	whole, pieces := "/public/session/"+play(`"supportedMimeTypes":["audio/mpeg"],"forceDirectPlay":true`)+"/track/1", "/hls/"+play(`"supportedMimeTypes":[],"forceTranscode":true`)+"/output-0.ts"

	// the first piece takes the server a moment to cut
	for range 100 {
		if got, err := request(t, server, http.MethodGet, pieces, ""); err == nil && got.status == http.StatusOK {
			started = []string{"/api/items/" + id + "/cover", pieces, whole}

			return started
		}
		time.Sleep(100 * time.Millisecond)
	}

	t.Fatal("the server did not cut the book into pieces in ten seconds")

	return nil
}

// handedOver reports whether an answer is the thing asked for: the subtitle's own words for a subtitle, and for the film or its sound an answer
// of some size that is not a page saying no.
func handedOver(address string, got answer) bool {
	if strings.Contains(address, "ubtitles") || strings.Contains(address, "UBTITLES") {
		return strings.Contains(got.body, subtitleText)
	}

	return got.status == http.StatusOK && len(got.body) > 1000
}

// docker runs a docker command and gives back what it printed.
func docker(t *testing.T, args ...string) string {
	t.Helper()

	out, err := exec.CommandContext(t.Context(), "docker", args...).CombinedOutput() //nolint:gosec // G204: docker, on the containers the suite was given
	if err != nil {
		t.Fatalf("docker %s: %v\n%s", strings.Join(args, " "), err, out)
	}

	return string(out)
}
