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

package watcher

import (
	"os"
	"path/filepath"
	"testing"
)

func TestChangesDirAdded(t *testing.T) {
	root := t.TempDir()
	t.Setenv("GOWORK", "off")
	for _, file := range []struct {
		name string
		text string
	}{
		{"app/go.mod", "module example.org/app\n\ngo 1.26.0\n\nrequire example.org/framework v0.0.0 //xgo:class\nreplace example.org/framework => ./framework\n"},
		{"app/gox.mod", "project main.scene Scene example.org/app/runtime\n"},
		{"app/framework/go.mod", "module example.org/framework\n\ngo 1.26.0\n"},
		{"app/framework/gox.mod", "project main.actor Actor example.org/framework\n"},
		{"app/plain/main.xgo", "println 42\n"},
		{"app/scenes/main.scene", "println 42\n"},
		{"app/actors/main.actor", "println 42\n"},
		{"app/_fixtures/input.xgo", "println 42\n"},
		{"app/generated/xgo_autogen.go", "package generated\n"},
	} {
		writeWatchFile(t, root, file.name, file.text)
	}

	changes := NewChanges(root)
	changes.DirAdded("app")
	want := []string{"app/plain", "app/scenes", "app/actors"}
	if len(changes.changed) != len(want) {
		t.Errorf("queued directories = %v, want %v", changes.changed, want)
	}
	for _, dir := range want {
		if _, ok := changes.changed[dir]; !ok {
			t.Errorf("directory %q was not queued", dir)
		}
	}
}

func TestChangesIgnore(t *testing.T) {
	t.Run("WorkspaceClasses", func(t *testing.T) {
		root := t.TempDir()
		writeWatchFile(t, root, "app/go.mod", "module example.org/app\n\ngo 1.26.0\n")
		writeWatchFile(t, root, "app/gox.mod", "project main.scene Scene example.org/app/runtime\n")
		writeWatchFile(t, root, "app/one/main.scene", "println 42\n")
		writeWatchFile(t, root, "app/two/main.scene", "println 42\n")
		writeWatchFile(t, root, "other/go.mod", "module example.org/other\n\ngo 1.26.0\n")
		writeWatchFile(t, root, "other/gox.mod", "project main.actor Actor example.org/other/runtime\n")
		writeWatchFile(t, root, "go.work", "go 1.26.0\n\nuse (\n\t./app\n\t./other\n)\n")
		workFile := filepath.Join(root, "go.work")
		t.Setenv("GOWORK", workFile)

		changes := NewChanges(root)
		if changes.Ignore("app/one/main.xgo", false) || len(changes.workspaces) != 0 {
			t.Fatal("ordinary XGo file was ignored or loaded workspace metadata")
		}
		if changes.Ignore("app/one/main.scene", false) {
			t.Fatal("workspace member classfile was ignored")
		}
		w := changes.workspaces[workFile]
		if w == nil || changes.Ignore("app/two/main.scene", false) ||
			changes.Ignore("other/main.actor", false) || !changes.Ignore("other/main.scene", false) ||
			changes.workspaces[workFile] != w {
			t.Fatal("class lookups did not reuse the workspace with per-module registrations")
		}

		writeWatchFile(t, root, "app/gox.mod", "project main.stage Stage example.org/app/runtime\n")
		if changes.Ignore("app/gox.mod", false) {
			t.Fatal("class metadata changes were ignored")
		}
		changes.FileChanged("app/gox.mod")
		if !changes.Ignore("app/one/main.scene", false) || changes.Ignore("app/one/main.stage", false) {
			t.Fatal("classfile extensions were not refreshed")
		}

		writeWatchFile(t, root, "go.work", "go 1.26.0\n\nuse ./app\n")
		if changes.Ignore("go.work", false) {
			t.Fatal("workspace metadata changes were ignored")
		}
		changes.FileChanged("go.work")
		if !changes.Ignore("other/main.actor", false) || changes.Ignore("app/one/main.stage", false) {
			t.Fatal("workspace membership was not refreshed")
		}
		if len(changes.changed) != 0 {
			t.Errorf("metadata changes queued packages: %v", changes.changed)
		}
	})

	t.Run("RetryInvalidClassMetadata", func(t *testing.T) {
		root := t.TempDir()
		t.Setenv("GOWORK", "off")
		writeWatchFile(t, root, "go.mod", "module example.org/app\n\ngo 1.26.0\n")
		writeWatchFile(t, root, "gox.mod", "project\n")
		changes := NewChanges(root)
		if !changes.Ignore("main.scene", false) {
			t.Fatal("recognized a classfile with invalid metadata")
		}

		writeWatchFile(t, root, "gox.mod", "project main.scene Scene example.org/app/runtime\n")
		if changes.Ignore("main.scene", false) {
			t.Fatal("did not retry class lookup after a metadata error")
		}
	})

	t.Run("LooseScript", func(t *testing.T) {
		t.Setenv("GOWORK", "off")
		changes := NewChanges(t.TempDir())
		if changes.Ignore("main.gsh", false) || !changes.Ignore("main.unknown", false) {
			t.Fatal("loose script class lookup did not use built-in registrations")
		}
	})
}

func writeWatchFile(t *testing.T, root, name, text string) {
	t.Helper()
	file := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(text), 0644); err != nil {
		t.Fatal(err)
	}
}
