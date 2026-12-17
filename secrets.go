package main

// The secrets broker and lane data.
//
// A lane's env_file (KEY=VALUE lines) goes into the lane's processes, and
// every value in it, or in the project's .env and .env.local, is replaced
// with [secret:NAME] in everything sent to the agent: command output, server
// logs, page reports, notes. The agent can use a secret without ever reading
// it. (Screenshots can't be scrubbed: a page that prints a secret shows it.)
//
// copy brings files or folders from the project into the lane's own
// checkout (a dev database, .env.local), so lanes don't share data.

import (
	"bufio"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	minSecretLen = 6       // shorter values ("true", "3000") aren't hidden: too many false hits
	maxCopyBytes = 1 << 30 // 1 GB of lane data
)

// parseEnv reads KEY=VALUE lines (export, quotes and comments allowed).
func parseEnv(r io.Reader) [][2]string {
	var out [][2]string
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		k, v, ok := strings.Cut(line, "=")
		k = strings.TrimSpace(k)
		if !ok || k == "" || strings.ContainsAny(k, " \t") {
			continue
		}
		v = strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' && v[len(v)-1] == '"' || v[0] == '\'' && v[len(v)-1] == '\'') {
			v = v[1 : len(v)-1]
		} else if i := strings.Index(v, " #"); i >= 0 {
			v = strings.TrimSpace(v[:i])
		}
		out = append(out, [2]string{k, v})
	}
	return out
}

// inside reports whether rel stays inside the project folder.
func inside(rel string) bool {
	if rel == "" || filepath.IsAbs(rel) {
		return false
	}
	c := filepath.Clean(rel)
	return c != ".." && !strings.HasPrefix(c, ".."+string(filepath.Separator))
}

// bringIn loads the lane's env file and secrets, and copies its data.
// src is the project folder the lane was started from.
func (l *lane) bringIn(src string) error {
	l.secrets = map[string]string{}
	add := func(pairs [][2]string) {
		for _, kv := range pairs {
			if len(kv[1]) >= minSecretLen {
				l.secrets[kv[1]] = kv[0]
			}
		}
	}
	// The project's own env files: hidden, not injected (the app reads them itself).
	for _, name := range []string{".env", ".env.local"} {
		if f, err := os.Open(filepath.Join(repoRoot(src), name)); err == nil {
			add(parseEnv(f))
			f.Close()
		}
	}
	if l.EnvFile != "" {
		path := l.EnvFile
		if !filepath.IsAbs(path) {
			path = filepath.Join(src, path)
		}
		f, err := os.Open(path)
		if err != nil {
			return fmt.Errorf("env_file: %v", err)
		}
		pairs := parseEnv(f)
		f.Close()
		add(pairs)
		for _, kv := range pairs {
			l.env = append(l.env, kv[0]+"="+kv[1])
		}
	}

	if len(l.Copy) == 0 {
		return nil
	}
	if l.worktree == "" {
		return fmt.Errorf("copy needs a lane with its own checkout (start it with ref or branch): this lane runs in the project folder itself")
	}
	var total int64
	for _, rel := range l.Copy {
		if !inside(rel) {
			return fmt.Errorf("copy: %q must be a path inside the project", rel)
		}
		from := filepath.Join(src, rel)
		to := filepath.Join(l.workdir, rel)
		err := filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.Type()&fs.ModeSymlink != 0 {
				return nil // links could point anywhere: skipped
			}
			r, _ := filepath.Rel(from, p)
			dst := filepath.Join(to, r)
			if d.IsDir() {
				return os.MkdirAll(dst, 0o755)
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			if total += info.Size(); total > maxCopyBytes {
				return fmt.Errorf("more than 1 GB")
			}
			return copyFile(p, dst, info.Mode())
		})
		if err != nil {
			return fmt.Errorf("copy %q: %v", rel, err)
		}
		fmt.Fprintf(l.logs, "copied %s into the lane\n", rel)
	}
	return nil
}

func copyFile(from, to string, mode fs.FileMode) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	os.MkdirAll(filepath.Dir(to), 0o755)
	out, err := os.OpenFile(to, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode.Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// redactor hides every running lane's secrets, longest first (so a value
// that contains another is hidden whole).
func (b *lab) redactor() *strings.Replacer {
	seen := map[string]string{}
	for _, l := range b.laneList() {
		l.mu.Lock()
		for v, k := range l.secrets {
			seen[v] = k
		}
		l.mu.Unlock()
	}
	if len(seen) == 0 {
		return nil
	}
	vals := make([]string, 0, len(seen))
	for v := range seen {
		vals = append(vals, v)
	}
	sort.Slice(vals, func(i, j int) bool { return len(vals[i]) > len(vals[j]) })
	var args []string
	for _, v := range vals {
		args = append(args, v, "[secret:"+seen[v]+"]")
	}
	return strings.NewReplacer(args...)
}

// redact applies the redactor to every text block of a reply.
func (b *lab) redact(content []map[string]any) {
	r := b.redactor()
	if r == nil {
		return
	}
	for _, c := range content {
		if t, ok := c["text"].(string); ok {
			c["text"] = r.Replace(t)
		}
	}
}
