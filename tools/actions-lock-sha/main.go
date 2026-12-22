// Copyright (c) 2022 NTT Communications Corporation
//
// This software is released under the MIT License.
// see https://github.com/nttcom/pola/blob/main/LICENSE

// Command actions-lock-sha puts commit SHA pins back after gh actions-lock.
//
// The workflows pin every action to a full commit SHA with the version in a
// trailing comment (checked by pinact), but gh actions-lock rewrites those
// pins to tags and keys .github/workflows/actions.lock by tag. A uses: line
// that pins a SHA needs a lockfile entry keyed by that SHA. Using the commit
// each lockfile entry records, this command
//
//   - rewrites every `uses: owner/repo[/path]@<ref>` in the workflows next to
//     the lockfile to `uses: owner/repo[/path]@<commit> # <ref>`, and
//   - replaces every 'owner/repo@<ref>' key and reference in the lockfile
//     with 'owner/repo@<commit>'.
//
// Run gh actions-lock --verify afterwards.
package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	// A dependency key line: four spaces, a quoted 'owner/repo@ref', a colon.
	keyLine = regexp.MustCompile(`^ {4}'([^'@]+)@([^']+)':\s*$`)
	// The commit line inside a dependency entry.
	commitLine = regexp.MustCompile(`^ {8}commit: 'sha1-([0-9a-f]{40})'\s*$`)
	// Any quoted 'owner/repo@ref' reference in the lockfile.
	quotedRef = regexp.MustCompile(`'([^'@\s]+)@([^'\s]+)'`)
	// A uses: line in a workflow, with an optional trailing comment.
	usesLine = regexp.MustCompile(`(?m)^(\s*(?:-\s+)?uses:\s+)([^@\s'"]+)@([^\s#'"]+)([ \t]*#[^\n]*)?$`)
	fullSHA  = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// entries maps each lockfile key, owner/repo@ref, to the commit it records.
type entries map[string]string

func parseEntries(lock []byte) (entries, error) {
	e := entries{}
	pending := ""

	for l := range bytes.SplitSeq(lock, []byte("\n")) {
		if m := keyLine.FindSubmatch(l); m != nil {
			pending = string(m[1]) + "@" + string(m[2])
			continue
		}

		if m := commitLine.FindSubmatch(l); m != nil && pending != "" {
			e[pending] = string(m[1])
			pending = ""
		}
	}

	if len(e) == 0 {
		return nil, errors.New("no dependency entries with a sha1 commit found")
	}

	return e, nil
}

// rekey returns the lockfile with every reference keyed by commit SHA.
func (e entries) rekey(lock []byte) ([]byte, error) {
	var missing error

	out := quotedRef.ReplaceAllFunc(lock, func(ref []byte) []byte {
		m := quotedRef.FindSubmatch(ref)

		sha, ok := e[string(m[1])+"@"+string(m[2])]
		if !ok {
			missing = errors.Join(missing, fmt.Errorf("no dependency entry for %s", ref))
			return ref
		}

		return []byte("'" + string(m[1]) + "@" + sha + "'")
	})

	return out, missing
}

// repin returns the workflow with every locked tag reference pinned by SHA.
// Lines that already pin a SHA, and actions the lockfile does not know (local
// ./ actions, docker:// images), are left alone.
func (e entries) repin(workflow []byte) []byte {
	return usesLine.ReplaceAllFunc(workflow, func(line []byte) []byte {
		m := usesLine.FindSubmatch(line)

		action, ref := string(m[2]), string(m[3])
		if fullSHA.MatchString(ref) {
			return line
		}

		parts := strings.SplitN(action, "/", 3)
		if len(parts) < 2 {
			return line
		}

		sha, ok := e[parts[0]+"/"+parts[1]+"@"+ref]
		if !ok {
			return line
		}

		return []byte(string(m[1]) + action + "@" + sha + " # " + ref)
	})
}

// readFile reads a file named on the command line or found next to it.
func readFile(path string) ([]byte, error) {
	b, err := os.ReadFile(path) //nolint:gosec // developer tool: the path comes from its own command line.
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}

	return b, nil
}

// writeIfChanged rewrites path with out, keeping its mode, unless out equals in.
func writeIfChanged(path string, in, out []byte) error {
	if bytes.Equal(in, out) {
		return nil
	}

	info, err := os.Stat(path) //nolint:gosec // developer tool: the path comes from its own command line.
	if err != nil {
		return fmt.Errorf("stat %s: %w", path, err)
	}

	//nolint:gosec // developer tool: the path comes from its own command line.
	if err := os.WriteFile(path, out, info.Mode().Perm()); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}

	return nil
}

func run(lockPath string) error {
	lock, err := readFile(lockPath)
	if err != nil {
		return err
	}

	e, err := parseEntries(lock)
	if err != nil {
		return fmt.Errorf("%s: %w", lockPath, err)
	}

	dir := filepath.Dir(lockPath)

	var workflows []string

	for _, pattern := range []string{"*.yml", "*.yaml"} {
		matches, err := filepath.Glob(filepath.Join(dir, pattern))
		if err != nil {
			return fmt.Errorf("list workflows: %w", err)
		}

		workflows = append(workflows, matches...)
	}

	for _, path := range workflows {
		in, err := readFile(path)
		if err != nil {
			return err
		}

		if err := writeIfChanged(path, in, e.repin(in)); err != nil {
			return err
		}
	}

	out, err := e.rekey(lock)
	if err != nil {
		return fmt.Errorf("%s: %w", lockPath, err)
	}

	return writeIfChanged(lockPath, lock, out)
}

func main() {
	path := ".github/workflows/actions.lock"
	if len(os.Args) > 1 {
		path = os.Args[1]
	}

	if err := run(path); err != nil {
		fmt.Fprintln(os.Stderr, "actions-lock-sha:", err)
		os.Exit(1)
	}
}
