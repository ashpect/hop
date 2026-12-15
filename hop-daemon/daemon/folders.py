"""Folder-sharing guardrails: what a receiver may point a file scope at.

Sharing a folder means remote senders' instructions run against everything
inside it, so `validate()` is the one place that decides whether a path is a
sane thing to expose. Two tiers, deliberately:

  * a HARD error refuses the path outright (whole home dir or a folder that
    holds it, key material, system trees) — no confirm can override it,
    because every one of those is a mistake rather than a choice;
  * a SOFT warning is shown and confirmed by the caller (a repo checkout, a very
    large tree) — legitimate sometimes, worth a second look always.

Paths are expanduser'd, absolutised AND realpath'd before any check, so a
symlink or a `~/x/../..` can't walk out of the denylist.

Stdlib only, like the rest of the package.
"""

from __future__ import annotations

import os

# A folder holding more than this many entries (recursively, counted lazily) is
# worth a warning: the owner probably didn't picture the whole tree.
LARGE_TREE = 500

# Absolute paths that are never shareable, whatever the owner types. Home and
# root are here because sharing them shares everything below, including the
# entries listed under them.
_DENY_EXACT = ("/",)
_DENY_HOME_RELATIVE = (".ssh", ".aws", ".gnupg", ".hop", ".config", ".gitconfig")
# Note /var: on macOS this also refuses anything under /var/folders (where
# tempfile puts its dirs, realpath'd to /private/var). That is intended — a
# receiver sharing a scratch dir is a mistake, not a use case.
_DENY_PREFIXES = ("/etc", "/var", "/usr", "/bin", "/sbin", "/System", "/Library",
                  "/private/etc", "/private/var")


def resolve(path: str) -> str:
    """~ + relative + symlinks collapsed into one canonical absolute path."""
    return os.path.realpath(os.path.abspath(os.path.expanduser(path.strip())))


def _within(path: str, top: str) -> bool:
    """path is top or inside it. Case-blind, as a Mac's disk is: there
    /users/x/.SSH is ~/.ssh, and realpath keeps the case as typed."""
    path, top = path.casefold(), top.casefold()
    return path == top or path.startswith(top + os.sep)


def _counts(path: str) -> tuple[int, bool]:
    """(entries seen, has a .git) — stops counting once past LARGE_TREE."""
    seen = 0
    has_git = False
    for root, dirnames, filenames in os.walk(path):
        if ".git" in dirnames:
            has_git = True
        seen += len(filenames)
        if seen > LARGE_TREE:
            break
    return seen, has_git


def validate(path: str) -> tuple[str | None, str | None, str | None]:
    """Check one candidate folder.

    Returns (resolved_path, hard_error, soft_warning). On a hard error the
    resolved path is still returned for the message, but the caller must refuse
    it. A soft warning is the caller's to confirm.
    """
    if not path.strip():
        return None, "no path given", None

    resolved = resolve(path)
    home = os.path.realpath(os.path.expanduser("~"))

    if resolved in _DENY_EXACT:
        return resolved, "that's the filesystem root — pick a specific folder.", None
    if resolved.casefold() == home.casefold():
        return resolved, ("that's your whole home directory — pick a specific "
                          "subfolder instead."), None
    if _within(home, resolved):
        return resolved, ("that folder holds your whole home folder. Pick a "
                          "folder inside your home folder instead."), None
    for name in _DENY_HOME_RELATIVE:
        # Resolved like the typed path: ~/.ssh may be a link (a dotfile manager
        # makes one), and a folder that holds where it leads holds it too.
        deny = os.path.realpath(os.path.join(home, name))
        if _within(resolved, deny) or _within(deny, resolved):
            return resolved, f"{deny} holds credentials or hop's own config — never shareable.", None
    for prefix in _DENY_PREFIXES:
        if _within(resolved, prefix):
            return resolved, f"{prefix} is a system directory — not shareable.", None

    if not os.path.exists(resolved):
        return resolved, "no such folder (create it first, or pick another).", None
    if not os.path.isdir(resolved):
        return resolved, "that's a file, not a folder.", None
    if not os.access(resolved, os.R_OK):
        return resolved, "that folder isn't readable by this user.", None

    count, has_git = _counts(resolved)
    bits = []
    if has_git:
        bits.append("contains a git repo")
    if count > LARGE_TREE:
        bits.append(f"holds more than {LARGE_TREE} files")
    if bits:
        return resolved, None, (" and ".join(bits) +
                                " — remote senders could read all of it.")
    return resolved, None, None
