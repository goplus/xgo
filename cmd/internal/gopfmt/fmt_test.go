/*
 * Copyright (c) 2026 The XGo Authors (xgo.dev). All rights reserved.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package gopfmt

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteFormattedFile(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	unavailable := filepath.Join(dir, "missing")
	t.Setenv("TMPDIR", unavailable)
	t.Setenv("TMP", unavailable)
	const name = "main.xgo"
	if err := os.WriteFile(name, []byte("println  42\n"), 0644); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(name)
	if err != nil {
		t.Fatal(err)
	}

	const formatted = "println 42\n"
	if err := writeFormattedFile(name, []byte(formatted)); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(name)
	if err != nil {
		t.Fatal(err)
	}
	if after.Mode().Perm() != before.Mode().Perm() {
		t.Errorf("file mode = %v, want %v", after.Mode(), before.Mode())
	}
	checkContents(t, name, formatted)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("unexpected files after formatting: %v", entries)
	}
}

func TestWalkerWalk(t *testing.T) {
	for _, tt := range []struct {
		name   string
		check  bool
		exists bool
	}{
		{"Move", false, false},
		{"Check", true, false},
		{"ExistingTarget", false, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			smart, moveGo, test := *flagSmart, *flagMoveGo, *flagTest
			prevRoot, prevProcessed, prevUnformatted := rootDir, procCnt, testErrCnt
			t.Cleanup(func() {
				*flagSmart, *flagMoveGo, *flagTest = smart, moveGo, test
				rootDir, procCnt, testErrCnt = prevRoot, prevProcessed, prevUnformatted
			})
			*flagSmart, *flagMoveGo, *flagTest = true, true, tt.check
			rootDir, procCnt, testErrCnt = dir, 0, 0

			source := filepath.Join(dir, "app.go")
			target := filepath.Join(dir, "app.xgo")
			keep := filepath.Join(dir, "keep.xgo")
			const original = "package app\n\nconst Answer = 42\n"
			const existing = "package app\n\nconst Existing = 7\n"
			if err := os.WriteFile(source, []byte(original), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(source, 0664); err != nil {
				t.Fatal(err)
			}
			before, err := os.Stat(source)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(keep, []byte(existing), 0644); err != nil {
				t.Fatal(err)
			}
			if tt.exists {
				if err := os.WriteFile(target, []byte(existing), 0644); err != nil {
					t.Fatal(err)
				}
			}

			err = filepath.WalkDir(dir, newWalker().walk)
			if tt.exists {
				if !errors.Is(err, fs.ErrExist) {
					t.Fatalf("format error = %v, want an existing target error", err)
				}
				if !strings.Contains(err.Error(), source) || !strings.Contains(err.Error(), target) {
					t.Errorf("format error = %v, want both paths", err)
				}
				checkContents(t, source, original)
				checkContents(t, target, existing)
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			checkContents(t, keep, existing)
			if tt.check {
				if testErrCnt != 1 {
					t.Errorf("pending changes = %d, want 1", testErrCnt)
				}
				checkContents(t, source, original)
				if _, err := os.Stat(target); !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("target stat error = %v, want a missing file error", err)
				}
				return
			}
			if _, err := os.Stat(source); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("source stat error = %v, want a missing file error", err)
			}
			after, err := os.Stat(target)
			if err != nil {
				t.Fatal(err)
			}
			if after.Mode().Perm() != before.Mode().Perm() {
				t.Errorf("target mode = %v, want %v", after.Mode(), before.Mode())
			}
			checkContents(t, target, original)
		})
	}
}

func checkContents(t *testing.T, name, want string) {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(data); got != want {
		t.Errorf("file %q contains %q, want %q", name, got, want)
	}
}
