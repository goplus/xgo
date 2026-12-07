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

package tool

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goplus/mod"
	"github.com/goplus/xgo/x/xgoenv"
)

func writeGoMod(t *testing.T, dir, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(body), 0644); err != nil {
		t.Fatal("write go.mod:", err)
	}
}

// TestClassfileRequires checks that classfile requires (declared via a
// `//gop:class` or `//xgo:class` marker) are detected, while ordinary requires
// are ignored.
func TestClassfileRequires(t *testing.T) {
	dir := t.TempDir()
	writeGoMod(t, dir, `module hello

go 1.24

require (
	github.com/goplus/yap v0.8.1 //gop:class
	github.com/goplus/spx v1.0.0 //xgo:class
	github.com/qiniu/x v1.13.10 // indirect
)
`)
	reqs, err := classfileRequires(filepath.Join(dir, "go.mod"))
	if err != nil {
		t.Fatal("classfileRequires:", err)
	}
	got := map[string]string{}
	for _, r := range reqs {
		got[r.Path] = r.Version
	}
	if v := got["github.com/goplus/yap"]; v != "v0.8.1" {
		t.Fatalf("yap version = %q, want v0.8.1", v)
	}
	if v := got["github.com/goplus/spx"]; v != "v1.0.0" {
		t.Fatalf("spx version = %q, want v1.0.0", v)
	}
	if _, ok := got["github.com/qiniu/x"]; ok {
		t.Fatal("github.com/qiniu/x should not be treated as a classfile require")
	}
	if len(reqs) != 2 {
		t.Fatalf("len(reqs) = %d, want 2", len(reqs))
	}
}

// TestClassfileRequiresNone ensures that a module with no classfile requires
// yields no entries.
func TestClassfileRequiresNone(t *testing.T) {
	dir := t.TempDir()
	writeGoMod(t, dir, `module plainhello

go 1.24

require github.com/qiniu/x v1.13.10 // indirect
`)
	reqs, err := classfileRequires(filepath.Join(dir, "go.mod"))
	if err != nil {
		t.Fatal("classfileRequires:", err)
	}
	if len(reqs) != 0 {
		t.Fatalf("classfileRequires = %v, want none", reqs)
	}
}

// TestKeepClassfileRequiresReAdds reproduces the core of issue #2175: `go mod
// tidy` strips a classfile require that no Go source imports. keepClassfileRequires
// must re-add it (with the classfile marker) so the declaration survives.
func TestKeepClassfileRequiresReAdds(t *testing.T) {
	dir := t.TempDir()
	// Simulate the state right after `go mod tidy` dropped the classfile require.
	writeGoMod(t, dir, `module hello

go 1.24
`)
	classMods := []classfileRequire{{Path: "github.com/goplus/yap", Version: "v0.8.1"}}
	if err := keepClassfileRequires(dir, classMods); err != nil {
		t.Fatal("keepClassfileRequires:", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		t.Fatal("read go.mod:", err)
	}
	out := string(data)
	if !strings.Contains(out, "github.com/goplus/yap v0.8.1") {
		t.Fatalf("classfile require was not re-added:\n%s", out)
	}
	if !strings.Contains(out, "xgo:class") && !strings.Contains(out, "gop:class") {
		t.Fatalf("classfile marker missing:\n%s", out)
	}

	// Reloading must report it as a classfile require again.
	reqs, err := classfileRequires(filepath.Join(dir, "go.mod"))
	if err != nil {
		t.Fatal("classfileRequires:", err)
	}
	if len(reqs) != 1 || reqs[0].Path != "github.com/goplus/yap" {
		t.Fatalf("reloaded classfile requires = %v, want github.com/goplus/yap", reqs)
	}
	if reqs[0].Version != "v0.8.1" {
		t.Fatalf("reloaded version = %q, want v0.8.1", reqs[0].Version)
	}
}

// TestKeepClassfileRequiresNoChange ensures that when the classfile require is
// still present, go.mod is left byte-for-byte unchanged.
func TestKeepClassfileRequiresNoChange(t *testing.T) {
	dir := t.TempDir()
	body := `module hello

go 1.24

require github.com/goplus/yap v0.8.1 //gop:class
`
	writeGoMod(t, dir, body)
	classMods := []classfileRequire{{Path: "github.com/goplus/yap", Version: "v0.8.1"}}
	if err := keepClassfileRequires(dir, classMods); err != nil {
		t.Fatal("keepClassfileRequires:", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		t.Fatal("read go.mod:", err)
	}
	if string(data) != body {
		t.Fatalf("go.mod changed unexpectedly:\n%s", string(data))
	}
}

// TestKeepClassfileRequiresEmpty is a no-op fast path when there are no
// classfile requires to preserve.
func TestKeepClassfileRequiresEmpty(t *testing.T) {
	if err := keepClassfileRequires(t.TempDir(), nil); err != nil {
		t.Fatal("keepClassfileRequires(nil):", err)
	}
}

func TestTidy(t *testing.T) {
	for _, tt := range []struct {
		name string
		use  string
		off  bool
	}{
		{name: "WorkspaceMember", use: "app"},
		{name: "WorkspaceNonMember", use: "other"},
		{name: "StandaloneModule", use: "other", off: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			workspace := t.TempDir()
			modDir := filepath.Join(workspace, "app")
			pkgDir := filepath.Join(modDir, "nested")
			libDir := filepath.Join(modDir, "lib")
			for _, dir := range []string{pkgDir, libDir, filepath.Join(workspace, tt.use)} {
				if err := os.MkdirAll(dir, 0755); err != nil {
					t.Fatal(err)
				}
			}
			if tt.use == "other" {
				writeGoMod(t, filepath.Join(workspace, "other"), "module example.org/other\n\ngo 1.26.0\n")
			}
			workFile := filepath.Join(workspace, "go.work")
			work := "go 1.26.0\n\nuse ./" + tt.use + "\n"
			if err := os.WriteFile(workFile, []byte(work), 0644); err != nil {
				t.Fatal(err)
			}
			if tt.off {
				workFile = "off"
			}
			t.Setenv("GOWORK", workFile)
			writeGoMod(t, modDir, "module example.org/app\n\ngo 1.26.0\n")
			if err := os.WriteFile(filepath.Join(libDir, "lib.go"), []byte("package lib\n\nconst Value = 42\n"), 0644); err != nil {
				t.Fatal(err)
			}
			source := `package nested

import "example.org/app/lib"

const Answer = lib.Value
`
			if err := os.WriteFile(filepath.Join(pkgDir, "answer.xgo"), []byte(source), 0644); err != nil {
				t.Fatal(err)
			}

			err := Tidy(pkgDir, &xgoenv.XGo{})
			generated := filepath.Join(pkgDir, autoGenFile)
			if tt.use == "other" && !tt.off {
				if !errors.Is(err, mod.ErrDirNotInWorkspace) || !strings.Contains(err.Error(), "GOWORK=off") {
					t.Fatalf("Tidy: got %v, want workspace membership error with GOWORK hint", err)
				}
				if _, err := os.Stat(generated); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("stat generated file: got %v, want %v", err, os.ErrNotExist)
				}
				return
			}
			if err != nil {
				t.Fatal("Tidy:", err)
			}
			data, err := os.ReadFile(generated)
			if err != nil {
				t.Fatal("read generated source:", err)
			}
			if !strings.Contains(string(data), "const Answer = lib.Value") {
				t.Fatalf("generated source does not include Answer:\n%s", data)
			}
		})
	}
}
