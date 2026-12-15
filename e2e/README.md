# End to end

1. Needs Go, a local MySQL with `root` and no password (the `mysql` command on the PATH), and the app built once: `cd hop-frontend && npm ci && npm run build`.
2. Run from this folder: `E2E=1 go test -count=1 -v -timeout 40m .` (about 6 minutes, most of it waiting for one minute grants and rules to end; without `E2E=1` every test skips).
3. It builds the server and the client itself, makes a database `hopv1_e2e_<random>` and drops it at the end, and uses ports 3951 to 3954 (and 5201 with `E2E_DEV_SERVER=1`, which also walks the app through its dev server). For a second run at the same time, `E2E_PORT_BASE` moves the four ports (the server's, then three doors), `E2E_DEV_PORT` the dev server's, and `E2E_DB_PREFIX` the start of the database's name (it must start with `hopv1_`).
4. Each subtest names the decision of `00-overview.md` (`D<nn>`) or the row of the examples table of `04-grants.md` (`Ex<nn>`) it proves; the server uses the fake model and the clients the fake agent (`impl/21-contract.md`, part 8).
5. The run folder (every client's home and hop folder, the logs) goes under the system's temp folder, or under `E2E_DIR`; `E2E_KEEP=1` keeps it, and its path is the first line the test logs. `E2E_HOLD=<file>` keeps the world up at the end, to look at the app through the MacBook's door, until that file is removed.
