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

// Package gopfmt implements the “gop fmt” command.
package gopfmt

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/goplus/mod"
	"github.com/goplus/mod/goxmod"
	"github.com/goplus/xgo/cmd/internal/base"
	"github.com/goplus/xgo/format"
	xgoparser "github.com/goplus/xgo/parser"

	goformat "go/format"
	"go/parser"
	"go/token"

	xformat "github.com/goplus/xgo/x/format"
)

// Cmd - xgo fmt
var Cmd = &base.Command{
	UsageLine: "xgo fmt [flags] path ...",
	Short:     "Format XGo packages",
}

var (
	flag        = &Cmd.Flag
	flagTest    = flag.Bool("t", false, "check whether formatting or requested migration is needed")
	flagNotExec = flag.Bool("n", false, "prints commands that would be executed")
	flagMoveGo  = flag.Bool("mvgo", false, "move .go files to .xgo files (only available in `--smart` mode)")
	flagSmart   = flag.Bool("smart", false, "convert Go code style into XGo style")
)

func init() {
	Cmd.Run = runCmd
}

var (
	testErrCnt = 0
	procCnt    = 0
	walkSubDir = false
	rootDir    = ""
)

func xgofmt(path string, classInfo xgoparser.ClassInfoFunc, smart, mvgo bool) (err error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var target []byte
	if smart {
		target, err = xformat.XGoStyleSource(src, classInfo, path)
	} else {
		if !mvgo && filepath.Ext(path) == ".go" {
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, path, src, parser.ParseComments)
			if err != nil {
				return err
			}
			var buf bytes.Buffer
			err = goformat.Node(&buf, fset, f)
			if err != nil {
				return err
			}
			target = buf.Bytes()
		} else {
			target, err = format.Source(src, classInfo, path)
		}
	}
	if err != nil {
		return
	}
	if !mvgo && bytes.Equal(src, target) {
		return
	}
	fmt.Println(path)
	if *flagTest {
		testErrCnt++
		return nil
	}
	if mvgo {
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		newPath := strings.TrimSuffix(path, ".go") + ".xgo"
		f, err := os.OpenFile(newPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return fmt.Errorf("move %s: %w", path, err)
		}
		if err := writeAndClose(f, target, info.Mode().Perm()); err != nil {
			return errors.Join(err, os.Remove(newPath))
		}
		return os.Remove(path)
	}
	return writeFormattedFile(path, target)
}

// writeFormattedFile replaces the original after writing and closing its replacement.
func writeFormattedFile(path string, target []byte) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path))
	if err != nil {
		return err
	}
	tmpfile := f.Name()
	err = writeAndClose(f, target, info.Mode().Perm())
	if err == nil {
		err = os.Rename(tmpfile, path)
	}
	if err != nil {
		return errors.Join(err, os.Remove(tmpfile))
	}
	return nil
}

// writeAndClose writes formatted source, sets its permissions, and closes f.
func writeAndClose(f *os.File, target []byte, perm fs.FileMode) error {
	_, err := f.Write(target)
	if err == nil {
		err = f.Chmod(perm)
	}
	return errors.Join(err, f.Close())
}

type walker struct {
	dirMap map[string]xgoparser.ClassInfoFunc
}

func newWalker() *walker {
	return &walker{dirMap: make(map[string]xgoparser.ClassInfoFunc)}
}

func (w *walker) walk(path string, d fs.DirEntry, err error) error {
	if err != nil {
		return err
	}
	if d.IsDir() {
		if !walkSubDir && path != rootDir {
			return filepath.SkipDir
		}
	} else {
		dir, _ := filepath.Split(path)
		fn, ok := w.dirMap[dir]
		if !ok {
			if c, err := classesOf(dir); err == nil {
				fn = c.ClassInfo
			} else {
				fn = xgoparser.DefaultClassInfo
			}
			w.dirMap[dir] = fn
		}
		smart := *flagSmart
		ext := filepath.Ext(path)
		mvgo := smart && *flagMoveGo && ext == ".go"
		switch ext {
		case ".go":
			ok = mvgo
		case ".xgo", ".gox", ".gop", ".gsh":
			ok = true
		default:
			_, _, ok = fn(filepath.Base(path))
		}
		if ok {
			procCnt++
			if *flagNotExec {
				fmt.Println("xgo fmt", path)
			} else {
				return xgofmt(path, fn, smart && (mvgo || ext != ".go"), mvgo)
			}
		}
	}
	return nil
}

func classesOf(dir string) (_ goxmod.Classes, err error) {
	w, err := mod.LoadFromDir(dir)
	if err != nil {
		return
	}
	return w.Classes(dir)
}

func report(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(2)
}

func runCmd(cmd *base.Command, args []string) {
	err := flag.Parse(args)
	if err != nil {
		log.Fatalln("parse input arguments failed:", err)
	}
	narg := flag.NArg()
	if narg < 1 {
		cmd.Usage(os.Stderr)
	}
	if *flagTest {
		defer func() {
			if testErrCnt > 0 {
				if *flagSmart && *flagMoveGo {
					fmt.Printf("total %d files need formatting or migration.\n", testErrCnt)
				} else {
					fmt.Printf("total %d files are not formatted.\n", testErrCnt)
				}
				os.Exit(1)
			}
		}()
	}
	walker := newWalker()
	for i := 0; i < narg; i++ {
		path := flag.Arg(i)
		walkSubDir = strings.HasSuffix(path, "/...")
		if walkSubDir {
			path = path[:len(path)-4]
		}
		procCnt = 0
		rootDir = path
		if err := filepath.WalkDir(path, walker.walk); err != nil {
			report(err)
		}
		if procCnt == 0 {
			fmt.Println("no XGo files in", path)
		}
	}
}

// -----------------------------------------------------------------------------
