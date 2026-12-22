// Copyright (c) 2022 NTT Communications Corporation
//
// This software is released under the MIT License.
// see https://github.com/nttcom/pola/blob/main/LICENSE

package main

import (
	"os"
	"path/filepath"
	"testing"
)

const tagKeyed = `version: 'v0.0.3'
workflows:
    '.github/workflows/docs.yml':
        - 'actions/checkout@v7.0.1'
        - 'actions/upload-pages-artifact@v5.0.1'
dependencies:
    'actions/checkout@v7.0.1':
        ref: 'v7.0.1'
        commit: 'sha1-3d3c42e5aac5ba805825da76410c181273ba90b1'
        owner_id: 44036562
        repo_id: 197814629
    'actions/upload-artifact@043fb46d1a93c77aae656e7c1c64a875d1fc6a0a':
        ref: 'v7.0.1'
        commit: 'sha1-043fb46d1a93c77aae656e7c1c64a875d1fc6a0a'
        owner_id: 44036562
        repo_id: 192625955
    'actions/upload-pages-artifact@v5.0.1':
        ref: 'v5.0.1'
        commit: 'sha1-184611a949513b20f61dfa428290541c8711cfdf'
        owner_id: 44036562
        repo_id: 496012378
        uses:
            - 'actions/upload-artifact@043fb46d1a93c77aae656e7c1c64a875d1fc6a0a'
`

const shaKeyed = `version: 'v0.0.3'
workflows:
    '.github/workflows/docs.yml':
        - 'actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1'
        - 'actions/upload-pages-artifact@184611a949513b20f61dfa428290541c8711cfdf'
dependencies:
    'actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1':
        ref: 'v7.0.1'
        commit: 'sha1-3d3c42e5aac5ba805825da76410c181273ba90b1'
        owner_id: 44036562
        repo_id: 197814629
    'actions/upload-artifact@043fb46d1a93c77aae656e7c1c64a875d1fc6a0a':
        ref: 'v7.0.1'
        commit: 'sha1-043fb46d1a93c77aae656e7c1c64a875d1fc6a0a'
        owner_id: 44036562
        repo_id: 192625955
    'actions/upload-pages-artifact@184611a949513b20f61dfa428290541c8711cfdf':
        ref: 'v5.0.1'
        commit: 'sha1-184611a949513b20f61dfa428290541c8711cfdf'
        owner_id: 44036562
        repo_id: 496012378
        uses:
            - 'actions/upload-artifact@043fb46d1a93c77aae656e7c1c64a875d1fc6a0a'
`

const tagWorkflow = `jobs:
  build:
    steps:
      - uses: actions/checkout@v7.0.1
        with:
          persist-credentials: false
      - name: Upload
        uses: actions/upload-pages-artifact@v5.0.1 # stale comment
      - uses: ./local-action
      - uses: docker://alpine:3
      - uses: actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5 # v7.1.0
`

const shaWorkflow = `jobs:
  build:
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1
        with:
          persist-credentials: false
      - name: Upload
        uses: actions/upload-pages-artifact@184611a949513b20f61dfa428290541c8711cfdf # v5.0.1
      - uses: ./local-action
      - uses: docker://alpine:3
      - uses: actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5 # v7.1.0
`

func mustEntries(t *testing.T, lock string) entries {
	t.Helper()

	e, err := parseEntries([]byte(lock))
	if err != nil {
		t.Fatal(err)
	}

	return e
}

func TestRekey(t *testing.T) {
	t.Parallel()

	for name, in := range map[string]string{"tag keyed": tagKeyed, "already sha keyed": shaKeyed} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := mustEntries(t, in).rekey([]byte(in))
			if err != nil {
				t.Fatal(err)
			}

			if string(got) != shaKeyed {
				t.Errorf("rekey() =\n%s\nwant\n%s", got, shaKeyed)
			}
		})
	}
}

func TestRekeyDanglingReference(t *testing.T) {
	t.Parallel()

	lock := "workflows:\n    'w.yml':\n        - 'a/b@v2'\n" +
		"dependencies:\n    'a/b@v1':\n        ref: 'v1'\n" +
		"        commit: 'sha1-3d3c42e5aac5ba805825da76410c181273ba90b1'\n"
	if _, err := mustEntries(t, lock).rekey([]byte(lock)); err == nil {
		t.Error("rekey() succeeded, want error")
	}
}

func TestParseEntriesEmpty(t *testing.T) {
	t.Parallel()

	if _, err := parseEntries([]byte("version: 'v0.0.3'\n")); err == nil {
		t.Error("parseEntries() succeeded, want error")
	}
}

func TestRepin(t *testing.T) {
	t.Parallel()

	e := mustEntries(t, tagKeyed)
	if got := string(e.repin([]byte(tagWorkflow))); got != shaWorkflow {
		t.Errorf("repin() =\n%s\nwant\n%s", got, shaWorkflow)
	}

	if got := string(e.repin([]byte(shaWorkflow))); got != shaWorkflow {
		t.Errorf("repin() on pinned workflow =\n%s", got)
	}
}

func TestRun(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	lock := filepath.Join(dir, "actions.lock")

	workflow := filepath.Join(dir, "docs.yml")
	for path, content := range map[string]string{lock: tagKeyed, workflow: tagWorkflow} {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if err := run(lock); err != nil {
		t.Fatal(err)
	}

	for path, want := range map[string]string{lock: shaKeyed, workflow: shaWorkflow} {
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}

		if string(got) != want {
			t.Errorf("%s after run =\n%s", filepath.Base(path), got)
		}
	}

	if err := run(filepath.Join(dir, "missing")); err == nil {
		t.Error("run() on a missing file succeeded, want error")
	}
}
