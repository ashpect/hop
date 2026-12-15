#!/usr/bin/env python3
"""Thin entrypoint for the hop receiver daemon.

    HOP_DAEMON_SECRET=ashish-secret python3 hopd.py --port 8001 --name ashish

Equivalent to `python3 -m daemon`. The real implementation is the `daemon/`
package; this file just launches it. (The old single-file prototypes
hop_daemon.py / hop_daemon_claudecode.py / hop_daemon_stub.py are kept as
references and are NOT this daemon.)
"""

from daemon.server import main

if __name__ == "__main__":
    main()
