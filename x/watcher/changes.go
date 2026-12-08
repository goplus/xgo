/*
 * Copyright (c) 2023 The XGo Authors (xgo.dev). All rights reserved.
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
	"errors"
	"io/fs"
	"log"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"github.com/goplus/mod"
	"github.com/goplus/mod/goxmod"
)

// -----------------------------------------------------------------------------------------

type none struct{}

type Changes struct {
	changed map[string]none
	mutex   sync.Mutex
	cond    sync.Cond

	workspaceMu sync.Mutex
	workspaces  map[string]*mod.Workspace

	root string
}

func NewChanges(root string) *Changes {
	root, _ = filepath.Abs(root)
	c := &Changes{
		changed:    make(map[string]none),
		workspaces: make(map[string]*mod.Workspace),
		root:       root + "/",
	}
	c.cond.L = &c.mutex
	return c
}

// hasClass reports whether the compiler recognizes ext in dir.
func (p *Changes) hasClass(dir, ext string) bool {
	gowork, gomod, err := mod.Discover(dir)
	if errors.Is(err, mod.ErrNoModule) {
		_, ok := goxmod.DefaultClasses().LookupClass(ext)
		return ok
	}
	if err != nil {
		return false
	}
	file, load := gomod, mod.LoadGoMod
	if gowork != "" {
		file, load = gowork, mod.LoadGoWork
	}
	w, err := p.loadWorkspace(file, load)
	if err != nil {
		return false
	}
	classes, err := w.Classes(dir)
	if err != nil {
		if !errors.Is(err, mod.ErrDirNotInWorkspace) {
			// Classes caches errors. Reload this workspace on the next lookup.
			p.workspaceMu.Lock()
			if p.workspaces[file] == w {
				delete(p.workspaces, file)
			}
			p.workspaceMu.Unlock()
		}
		return false
	}
	_, ok := classes.LookupClass(ext)
	return ok
}

// loadWorkspace reuses the compiler workspace for a go.mod or go.work file.
func (p *Changes) loadWorkspace(file string, load func(string) (*mod.Workspace, error)) (*mod.Workspace, error) {
	p.workspaceMu.Lock()
	defer p.workspaceMu.Unlock()
	if w := p.workspaces[file]; w != nil {
		return w, nil
	}
	w, err := load(file)
	if err != nil {
		return nil, err
	}
	p.workspaces[file] = w
	if debugMod {
		log.Println("Mod:", file)
	}
	return w, nil
}

// clearWorkspaces discards cached class and dependency metadata.
func (p *Changes) clearWorkspaces() {
	p.workspaceMu.Lock()
	clear(p.workspaces)
	p.workspaceMu.Unlock()
}

func (p *Changes) Fetch(fullPath bool) (dir string) {
	p.mutex.Lock()
	for len(p.changed) == 0 {
		p.cond.Wait()
	}
	for dir = range p.changed {
		delete(p.changed, dir)
		break
	}
	p.mutex.Unlock()
	if fullPath {
		dir = p.root + dir
	}
	return
}

func (p *Changes) Ignore(name string, isDir bool) bool {
	for part := range strings.SplitSeq(name, "/") {
		if strings.HasPrefix(part, "_") {
			return true
		}
	}
	if isDir {
		return false
	}
	dir, fname := path.Split(name)
	if isHiddenTemp(fname) || isAutogen(fname) {
		return true
	}
	if isModuleFile(fname) {
		return false
	}
	ext := path.Ext(fname)
	switch ext {
	case ".xgo", ".gop", ".go", ".gox":
		return false
	case "":
		return true
	}
	return !p.hasClass(p.root+dir, ext)
}

func (p *Changes) FileChanged(name string) {
	if isModuleFile(path.Base(name)) {
		p.clearWorkspaces()
		return
	}
	dir := path.Dir(name)
	p.mutex.Lock()
	n := len(p.changed)
	p.changed[dir] = none{}
	p.mutex.Unlock()
	if n == 0 {
		p.cond.Broadcast()
	}
}

func (p *Changes) EntryDeleted(name string, isDir bool) {
	if isDir {
		p.clearWorkspaces()
	} else {
		p.FileChanged(name)
	}
}

// DirAdded queues packages from a newly added directory using workspace-relative paths.
func (p *Changes) DirAdded(name string) {
	dir := p.root + name
	filepath.WalkDir(dir, func(entry string, d fs.DirEntry, err error) error {
		if err != nil {
			log.Println("[ERROR] watcher scan:", err)
			return nil
		}
		rel, err := filepath.Rel(p.root, entry)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if p.Ignore(rel, true) {
				return filepath.SkipDir
			}
			return nil
		}
		if !p.Ignore(rel, false) {
			p.FileChanged(rel)
		}
		return nil
	})
}

// isModuleFile reports whether a change to name can invalidate workspace metadata.
func isModuleFile(name string) bool {
	switch name {
	case "go.mod", "go.work", "gox.mod", "gop.mod":
		return true
	}
	return false
}

// pattern: xgo_autogen*.go
func isAutogen(fname string) bool {
	return strings.HasPrefix(fname, "xgo_autogen") && strings.HasSuffix(fname, ".go")
}

// pattern: .* or *~
func isHiddenTemp(fname string) bool {
	return strings.HasPrefix(fname, ".") || strings.HasSuffix(fname, "~")
}

// -----------------------------------------------------------------------------------------
