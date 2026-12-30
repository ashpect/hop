package e2e

// The home server of deploy/dev/ (docs/selfhost.md), for real: up.sh builds and
// starts the server and its database in Docker, with the fake model; two
// people make accounts and connect; a real client joins with hop init and
// answers a read sent over /mcp; the data stays when hop is stopped and
// started again; a backup comes back after a wipe; down.sh --wipe asks first
// and leaves nothing. It needs Docker, and runs only with E2E_SELFHOST=1
// (README.md), never with E2E=1.

import (
	"cmp"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestSelfHost(t *testing.T) {
	if os.Getenv("E2E_SELFHOST") != "1" {
		t.Skip("the home server run needs Docker and E2E_SELFHOST=1 (see README.md)")
	}
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "deploy", "dev")
	envFile := filepath.Join(dir, ".env")
	if _, err := os.Stat(envFile); err == nil {
		t.Fatal("deploy/dev/.env is there already, so a home server may run from this folder: move it away first, this run makes its own")
	}
	project := cmp.Or(os.Getenv("COMPOSE_PROJECT_NAME"), "hop-dev-test")
	if regexp.MustCompile(`^hop-dev(-[0-9]+)?$`).MatchString(project) {
		t.Fatal("COMPOSE_PROJECT_NAME is a name up.sh gives a real home server")
	}
	port := envPort("HOP_PORT", 3957)
	tmp := runFolder(t)
	w := &world{t: t, top: t, root: root, tmp: tmp, url: "http://127.0.0.1:" + strconv.Itoa(port), p: map[string]*person{},
		app: filepath.Join(root, "hop-frontend", "dist")}
	build(t, filepath.Join(root, "hop-client"), filepath.Join(tmp, "bin", "hop-client"), "./cmd/hop")
	fakeModel := filepath.Join(tmp, "fake-model.json")
	writeJSON(t, fakeModel, map[string]any{"rules": []any{}, "screen": []any{}})
	os.Chmod(fakeModel, 0o644) // the server in the container reads it as a user of its own
	w.agentPath = filepath.Join(tmp, "fake-agent.json")
	writeJSON(t, w.agentPath, fakeAgentScript())

	// The scripts run with only what Docker needs, so no key of this shell
	// reaches the server. The project's name is given to the first run only,
	// which keeps it in .env: from then on every script and every docker
	// compose in deploy/dev/ takes it from there, as for a real home server.
	env := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME"), "HOP_FAKE_MODEL=" + fakeModel}
	firstRun := append(slices.Clip(env), "COMPOSE_PROJECT_NAME="+project, "HOP_PORT="+strconv.Itoa(port), "HOP_ADDRESS=127.0.0.1")
	script := func(t *testing.T, env []string, name, stdin string, args ...string) (string, error) {
		t.Helper()
		cmd := exec.Command(filepath.Join(dir, name), args...)
		cmd.Env, cmd.Stdin = env, strings.NewReader(stdin)
		out, err := cmd.CombinedOutput()
		t.Logf("%s %s:\n%s", name, strings.Join(args, " "), out)
		return string(out), err
	}
	must := func(t *testing.T, env []string, name, stdin string, args ...string) string {
		t.Helper()
		out, err := script(t, env, name, stdin, args...)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return out
	}
	docker := func(t *testing.T, stdin string, args ...string) string { // its standard output only
		t.Helper()
		cmd := exec.Command("docker", args...)
		var errs strings.Builder
		cmd.Dir, cmd.Env, cmd.Stdin, cmd.Stderr = dir, env, strings.NewReader(stdin), &errs
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("docker %s: %v\n%s%s", strings.Join(args, " "), err, out, errs.String())
		}
		return string(out)
	}
	left := func(t *testing.T, kind string) []string { // what of this project Docker still holds
		t.Helper()
		args := []string{kind, "ls", "--quiet", "--filter", "label=com.docker.compose.project=" + project}
		if kind == "container" {
			args = append(args, "--all")
		}
		return strings.Fields(docker(t, "", args...))
	}
	t.Cleanup(func() { // whatever happened: this project's containers, volume, network and image, and its .env
		if _, err := os.Stat(envFile); err == nil {
			down := exec.Command("docker", "compose", "-p", project, "down", "--volumes")
			down.Dir, down.Env = dir, env
			down.Run()
			os.Remove(envFile)
		}
		rm := exec.Command("docker", "image", "rm", project+"-server")
		rm.Env = env
		rm.Run()
	})
	signIn := func(t *testing.T, who string) int {
		t.Helper()
		var me struct {
			Token string `json:"token"`
		}
		r := w.call("", "POST", "/api/v1/login", map[string]string{"username": who, "password": password})
		if r.status == 200 {
			r.decode(t, &me)
			w.p[who].jwt = me.Token
		}
		return r.status
	}
	step := func(name string, f func(t *testing.T)) {
		if !t.Run(name, func(t *testing.T) { w.t = t; f(t) }) {
			t.FailNow()
		}
		w.t = t
	}

	var settings map[string]string
	step("Up_MakesItsSettings_BuildsAndStarts", func(t *testing.T) {
		out := must(t, firstRun, "up.sh", "")
		info, err := os.Stat(envFile)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("deploy/dev/.env: %v %v", info, err)
		}
		settings = map[string]string{}
		for _, line := range strings.Split(readFile(t, envFile), "\n") {
			if k, v, ok := strings.Cut(line, "="); ok && !strings.HasPrefix(k, "#") {
				settings[k] = v
			}
		}
		// .env names the project, so another copy of the repo, with a .env of
		// its own, is another hop in Docker.
		equal(t, "the project's name", settings["COMPOSE_PROJECT_NAME"], project)
		equal(t, "the address for other computers", settings["PUBLIC_BASE_URL"], w.url)
		equal(t, "on this computer only", settings["HOP_BIND"]+" "+settings["HOP_PORT"], "127.0.0.1 "+strconv.Itoa(port))
		equal(t, "no key with the fake model", settings["ANTHROPIC_API_KEY"], "")
		for _, k := range []string{"JWT_SECRET", "OAUTH_SIGNING_KEY", "DB_PASSWORD"} {
			if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(settings[k]) {
				t.Fatalf("%s is not a new random secret", k)
			}
			if strings.Contains(out, settings[k]) {
				t.Fatalf("up.sh printed %s", k)
			}
		}
		for _, said := range []string{"FOR TESTS ONLY: the server answers from the fake model", "hop is running at " + w.url,
			"open " + w.url + " in a browser on this computer", "build/hop init --server " + w.url,
			"it is not encrypted", "network you trust", "Anyone who can reach it can make an account there",
			"To stop hop: deploy/dev/down.sh"} {
			contains(t, "up.sh said", out, said)
		}
		// Only the server's port is published, and only on this computer.
		ports := docker(t, "", "ps", "--filter", "label=com.docker.compose.project="+project, "--format", "{{.Names}} {{.Ports}}")
		equal(t, "what is published", strings.Count(ports, "->"), 1)
		contains(t, "the server's port", ports, "127.0.0.1:"+strconv.Itoa(port)+"->3931/tcp")
	})

	step("HopPortAndHopAddress_AreRefusedOnceEnvIsThere", func(t *testing.T) {
		// As after a first run that failed on a port in use: another one is asked for.
		before := readFile(t, envFile)
		for _, setting := range []string{"HOP_PORT=" + strconv.Itoa(port+2), "HOP_ADDRESS=192.168.1.10"} {
			out, err := script(t, append(slices.Clip(env), setting), "up.sh", "")
			if err == nil {
				t.Fatalf("up.sh with %s and a .env there already went on with no word", setting)
			}
			contains(t, "up.sh said", out, "deploy/dev/.env is there already")
			contains(t, "up.sh said", out, "change it in HOP_PORT and in PUBLIC_BASE_URL in deploy/dev/.env")
			equal(t, "deploy/dev/.env", readFile(t, envFile), before)
		}
	})

	step("TheAppAndTheSignUpPage_AreOnTheServer", func(t *testing.T) {
		for _, p := range []string{"/", "/device?code=HOP-ABC234", "/people"} {
			r := send(t, newRequest(t, "GET", w.url+p, nil))
			if r.status != 200 || !strings.Contains(r.text, `<div id="root"></div>`) || r.header.Get("X-Frame-Options") != "DENY" {
				t.Fatalf("the app at %s: %d %.80s", p, r.status, r.text)
			}
			if p == "/" {
				js := regexp.MustCompile(`src="(/assets/[^"]+\.js)"`).FindStringSubmatch(r.text)
				if js == nil {
					t.Fatal("no script in the app's page")
				}
				if s := send(t, newRequest(t, "GET", w.url+js[1], nil)); s.status != 200 || !strings.HasPrefix(s.header.Get("Content-Type"), "text/javascript") {
					t.Fatalf("the app's script: %d %s", s.status, s.header.Get("Content-Type"))
				}
			}
		}
		refused(t, "an unknown path of the server's own", send(t, newRequest(t, "GET", w.url+"/api/v1/no-such-route", nil)), 404, "404 page not found")
	})

	step("TwoPeopleSignUpAndConnect", func(t *testing.T) {
		w.signUp("maya", "Maya Iyer")
		w.signUp("dev", "Dev Mehta")
		w.connect("dev", "maya")
	})

	var mac *hopClient
	var grantID int64
	step("ADeviceJoins_AReadOverMCPRunsOnIt", func(t *testing.T) {
		writeFile(t, filepath.Join(tmp, "mac", "hop", "client-notes.md"), notesText)
		mac = w.initClient("MacBook", "mac", port+1)
		if !strings.HasPrefix(mac.signInPage, w.url+"/device?code=HOP-") {
			t.Fatalf("hop init sent Maya to %q", mac.signInPage)
		}
		mac.run()
		w.top.Cleanup(mac.stop)
		eventually(t, 20*time.Second, "the MacBook's file is registered", func() bool { return w.resource("maya", "client-notes.md") != nil })
		w.switchAction("maya", "client-notes.md", "read", true)
		o := w.request("dev", "maya", "client-notes.md", "read", period("1h"))
		told(t, o, "waiting", "Access request not approved yet.")
		w.decide("maya", o.ID, "allow")
		eventually(t, 30*time.Second, "the read runs on the MacBook", func() bool { return w.item(o.ID).State == "ran" })
		got := w.request("dev", "maya", "client-notes.md", "read", period("1h"))
		ranFile(t, got, "client-notes.md")
		equal(t, "the file", string(downloadBytes(t, got.Res.URL)), notesText)
		equal(t, "runs on the MacBook", mac.runs(o.ID), 1)
		g := w.grantOf("dev", "client-notes.md", "read")
		if g == nil {
			t.Fatal("no grant")
		}
		grantID = g.ID
	})

	step("StopAndStart_TheAccountsAndTheGrantStay", func(t *testing.T) {
		before := readFile(t, envFile)
		contains(t, "down.sh", must(t, env, "down.sh", ""), "hop is stopped. Its data is kept")
		equal(t, "containers after down.sh", len(left(t, "container")), 0)
		equal(t, "the database's volume after down.sh", len(left(t, "volume")), 1)

		// .env is lost (git clean -xfd, a new clone in the same place) while the data stays.
		// A new .env would hold a password the database refuses: up.sh makes
		// none, and says how to get back to the data.
		kept := filepath.Join(tmp, "env-kept")
		if err := os.Rename(envFile, kept); err != nil {
			t.Fatal(err)
		}
		out, err := script(t, firstRun, "up.sh", "")
		if _, made := os.Stat(envFile); made == nil {
			t.Fatal("up.sh made a new .env over the data of an earlier start")
		}
		if err == nil {
			t.Fatal("up.sh with no .env and the data of an earlier start went on")
		}
		contains(t, "up.sh said", out, "is still in Docker, in the volume "+project+"_db")
		contains(t, "up.sh said", out, "Put your copy of it back in deploy/dev/")
		equal(t, "the volume", len(left(t, "volume")), 1)
		if err := os.Rename(kept, envFile); err != nil {
			t.Fatal(err)
		}

		out = must(t, env, "up.sh", "")
		equal(t, "deploy/dev/.env is used as it is", readFile(t, envFile), before)
		if strings.Contains(out, "Made deploy/dev/.env") {
			t.Fatal("up.sh made a new .env")
		}
		for _, who := range []string{"maya", "dev"} {
			equal(t, who+" signs in again", signIn(t, who), 200)
		}
		if g := w.grantOf("dev", "client-notes.md", "read"); g == nil || g.ID != grantID {
			t.Fatalf("Dev's grant after the restart: %+v", g)
		}
		// The client comes back by itself, up to 30 seconds after the server, and
		// cannot be reached until then. The grant still lets a read through.
		var o outcome
		eventually(t, 90*time.Second, "the MacBook can be reached again", func() bool {
			o = w.request("dev", "maya", "client-notes.md", "read", period("1h"))
			return o.State != "failed"
		})
		ranFile(t, o, "client-notes.md")
	})

	step("Backup_ComesBackAfterAWipe", func(t *testing.T) {
		// As docs/selfhost.md says: a dump while hop runs.
		dump := docker(t, "", "compose", "exec", "-T", "db", "sh", "-c", `MYSQL_PWD="$MYSQL_PASSWORD" mysqldump -uhop --no-tablespaces --single-transaction hop`)
		contains(t, "the backup", dump, "CREATE TABLE `grants`")
		contains(t, "the backup", dump, "'maya'")
		mac.stop() // a fresh server does not know its credential, and would end it
		must(t, env, "down.sh", "wipe\n", "--wipe")
		must(t, env, "up.sh", "")
		equal(t, "maya on a new, empty hop", signIn(t, "maya"), http.StatusNotFound)
		// Back, with hop's server stopped while the backup goes in.
		docker(t, "", "compose", "stop", "server")
		docker(t, dump, "compose", "exec", "-T", "db", "sh", "-c", `MYSQL_PWD="$MYSQL_PASSWORD" mysql -uhop hop`)
		docker(t, "", "compose", "start", "server")
		eventually(t, 60*time.Second, "hop answers again", func() bool {
			r, err := http.Get(w.url + "/health")
			if err != nil {
				return false
			}
			r.Body.Close()
			return r.StatusCode == 200
		})
		for _, who := range []string{"maya", "dev"} {
			equal(t, who+" signs in after the backup came back", signIn(t, who), 200)
		}
		if g := w.grantOf("dev", "client-notes.md", "read"); g == nil || g.ID != grantID {
			t.Fatalf("Dev's grant after the backup came back: %+v", g)
		}
	})

	step("Wipe_AsksFirst_ThenLeavesNothing", func(t *testing.T) {
		out, err := script(t, env, "down.sh", "no\n", "--wipe")
		if err == nil || !strings.Contains(out, "Nothing was removed.") {
			t.Fatalf("down.sh --wipe without wipe typed: %v", err)
		}
		equal(t, "the volume after a no", len(left(t, "volume")), 1)
		contains(t, "down.sh --wipe", must(t, env, "down.sh", "wipe\n", "--wipe"), "hop is stopped, and its data is removed.")
		for _, kind := range []string{"container", "volume", "network"} {
			if l := left(t, kind); len(l) != 0 {
				t.Fatalf("a %s of %s is left: %v", kind, project, l)
			}
		}
	})
}
