/*
 * Copyright (c) 2021 The XGo Authors (xgo.dev). All rights reserved.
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
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/goplus/mod"
	"github.com/goplus/mod/gomod"
	"github.com/goplus/xgo/x/xgoenv"
	"github.com/qiniu/x/errors"
	"golang.org/x/mod/modfile"
)

// Tidy generates Go files and tidies the Go module that contains dir.
func Tidy(dir string, xgo *xgoenv.XGo) (err error) {
	gomod, err := (mod.Finder{}).FindGoMod(dir)
	if err != nil {
		if errors.Is(err, mod.ErrNoModule) {
			return errors.NewWith(ErrNotFound, `no go.mod found`, -2, "tool.Tidy", dir)
		}
		return
	}
	modRoot := filepath.Dir(gomod)
	w, err := mod.LoadFromDir(dir)
	if err != nil {
		return
	}
	if w.File != nil {
		if _, err := w.Classes(modRoot); err != nil {
			if errors.Is(err, mod.ErrDirNotInWorkspace) {
				return fmt.Errorf("%w (run with GOWORK=off to tidy this module)", err)
			}
			return err
		}
	}

	// Remember the classfile dependencies (declared via `//gop:class` or
	// `//xgo:class` require directives) before running `go mod tidy`. The native
	// `go mod tidy` only sees Go imports, so a classfile module that is referenced
	// implicitly (via a classfile import, or not yet referenced by any source
	// file) looks unused to it and gets dropped from go.mod. We re-add them
	// afterwards so that `xgo mod tidy` behaves like running `xgo get` for
	// classfile deps.
	classMods, err := classfileRequires(gomod)
	if err != nil {
		return
	}

	conf := &Config{XGo: xgo, Workspace: w}
	err = genGoDir(modRoot, conf, true, true, 0)
	if err != nil {
		return
	}

	cmd := exec.Command("go", "mod", "tidy")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Dir = modRoot
	err = cmd.Run()
	if err != nil {
		return
	}

	return keepClassfileRequires(modRoot, classMods)
}

// classfileRequire is a classfile module dependency declared in go.mod via a
// `//gop:class` (or `//xgo:class`) require directive.
type classfileRequire struct {
	Path    string
	Version string
}

// classfileRequires returns the classfile module requires declared in the
// go.mod at gomod, keeping the version recorded for each one.
func classfileRequires(gomod string) ([]classfileRequire, error) {
	data, err := os.ReadFile(gomod)
	if err != nil {
		return nil, err
	}
	f, err := modfile.Parse(gomod, data, nil)
	if err != nil {
		return nil, err
	}
	var reqs []classfileRequire
	for _, r := range f.Require {
		if isClassRequire(r) {
			reqs = append(reqs, classfileRequire{Path: r.Mod.Path, Version: r.Mod.Version})
		}
	}
	return reqs, nil
}

// keepClassfileRequires re-adds classfile module requires that `go mod tidy`
// may have dropped, re-applying the `//xgo:class` marker (as `xgo get` does) so
// that the classfile dependency declaration survives. A dropped require is
// restored at the version recorded before `go mod tidy` ran, not re-resolved
// against the module graph. It does nothing when every classfile require is
// still present.
func keepClassfileRequires(modRoot string, classMods []classfileRequire) (err error) {
	if len(classMods) == 0 {
		return nil
	}
	modObj, err := gomod.Load(filepath.Join(modRoot, "go.mod"))
	if err != nil {
		return
	}
	have := make(map[string]bool, len(modObj.Require))
	for _, r := range modObj.Require {
		have[r.Mod.Path] = true
	}
	changed := false
	for _, c := range classMods {
		if have[c.Path] {
			continue
		}
		if err = modObj.AddRequire(c.Path, c.Version, true); err != nil {
			return
		}
		changed = true
	}
	if !changed {
		return nil
	}
	return modObj.Save()
}
