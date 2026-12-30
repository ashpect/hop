package box

import (
	"io/fs"
	"path"
	"strings"
)

// leftOut reports whether a name is never copied out of a resource: .git,
// and .env files (02-resources.md, open point 6).
func leftOut(name string) bool {
	return name == ".git" || name == ".env" || strings.HasPrefix(name, ".env.") || strings.HasSuffix(name, ".env")
}

// Secret reports whether d is named like a key or a password. It goes out all
// the same, and the owner is warned. Names only: nothing is opened.
func Secret(d fs.DirEntry) bool {
	name := strings.ToLower(d.Name())
	switch name {
	case ".ssh", ".aws", ".gnupg", ".netrc", ".npmrc", ".pypirc", ".git-credentials",
		"credentials.json", "secrets.yaml", "secrets.yml", "secrets.json":
		return true
	}
	switch path.Ext(name) {
	case ".pub":
		return false
	case ".pem", ".p12", ".pfx":
		return true
	case ".key": // a Keynote deck is one too, and larger
		info, err := d.Info()
		return err == nil && info.Mode().IsRegular() && info.Size() < 16<<10
	}
	// .env: one that leftOut does not name, such as .envrc or .ENV
	for _, p := range []string{".env", "id_rsa", "id_dsa", "id_ecdsa", "id_ed25519"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return strings.HasPrefix(name, "service-account") && strings.HasSuffix(name, ".json")
}

// rule is one line of a .gitignore file.
type rule struct {
	base     string   // the folder of the .gitignore, relative to the root; "" for the root
	parts    []string // the pattern, split on "/"
	anchored bool     // a "/" at the start or in the middle: matched from base, not at any depth
	dirOnly  bool     // a "/" at the end: folders only
	negate   bool     // "!": brings back what an earlier line left out
}

// ignorer holds every .gitignore rule in effect for a folder, outer files first.
type ignorer []rule

// parseGitignore reads one .gitignore file found in the folder base.
func parseGitignore(base string, data []byte) []rule {
	var out []rule
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimRight(line, "\r ")
		if line == "" || line[0] == '#' {
			continue
		}
		r := rule{base: base}
		switch {
		case line[0] == '!':
			r.negate, line = true, line[1:]
		case strings.HasPrefix(line, `\!`), strings.HasPrefix(line, `\#`):
			line = line[1:]
		}
		r.dirOnly = strings.HasSuffix(line, "/")
		line = strings.TrimRight(line, "/")
		if line == "" {
			continue
		}
		r.anchored = strings.Contains(line, "/")
		r.parts = strings.Split(strings.TrimPrefix(line, "/"), "/")
		out = append(out, r)
	}
	return out
}

// ignored reports whether rel, a slash path from the root, is left out. As in
// git, the last rule that matches decides.
func (ig ignorer) ignored(rel string, isDir bool) bool {
	out := false
	for _, r := range ig {
		if r.dirOnly && !isDir {
			continue
		}
		sub := rel
		if r.base != "" {
			if !strings.HasPrefix(rel, r.base+"/") {
				continue
			}
			sub = rel[len(r.base)+1:]
		}
		var hit bool
		if r.anchored {
			hit = matchParts(r.parts, strings.Split(sub, "/"))
		} else {
			hit = matchSegment(r.parts[0], path.Base(sub))
		}
		if hit {
			out = !r.negate
		}
	}
	return out
}

// matchParts matches a split pattern against a split path, with "**" for any
// number of folders.
func matchParts(pat, name []string) bool {
	for len(pat) > 0 {
		if pat[0] == "**" {
			pat = pat[1:]
			if len(pat) == 0 {
				return true
			}
			for i := 0; i <= len(name); i++ {
				if matchParts(pat, name[i:]) {
					return true
				}
			}
			return false
		}
		if len(name) == 0 || !matchSegment(pat[0], name[0]) {
			return false
		}
		pat, name = pat[1:], name[1:]
	}
	return len(name) == 0
}

func matchSegment(pat, name string) bool {
	ok, err := path.Match(pat, name)
	return err == nil && ok
}
