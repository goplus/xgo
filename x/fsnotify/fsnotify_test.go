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

package fsnotify

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestWatchRecursive(t *testing.T) {
	for _, tt := range []struct {
		name    string
		dir     string
		blocked string
		want    []string
		wantErr error
	}{
		{name: "SkipIgnoredAndInaccessibleDirectories", dir: ".", blocked: "blocked", want: []string{".", "active", "active/pkg", "later"}},
		{name: "FilterRelativeToWatchRoot", dir: "active", want: []string{"active", "active/pkg"}},
		{name: "RegistrationFailureAtRoot", dir: ".", blocked: ".", wantErr: fs.ErrPermission},
		{name: "MissingRoot", dir: "missing", wantErr: fs.ErrNotExist},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			for _, dir := range []string{"_ignored/nested", "active/_ignored", "active/pkg", "blocked/pkg", "later"} {
				if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(dir)), 0755); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(filepath.Join(root, "active", "source.xgo"), nil, 0644); err != nil {
				t.Fatal(err)
			}
			var got []string
			add := func(dir string) error {
				rel, err := filepath.Rel(root, dir)
				if err != nil {
					t.Fatal(err)
				}
				rel = filepath.ToSlash(rel)
				if rel == tt.blocked {
					return fs.ErrPermission
				}
				got = append(got, rel)
				return nil
			}
			ignore := func(name string, isDir bool) bool {
				return isDir && (name == "_ignored" || name == "active/_ignored")
			}
			err := watchRecursive(add, root, filepath.Join(root, tt.dir), ignore)
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("watchRecursive: got %v, want %v", err, tt.wantErr)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("watched directories = %v, want %v", got, tt.want)
			}
		})
	}
}
