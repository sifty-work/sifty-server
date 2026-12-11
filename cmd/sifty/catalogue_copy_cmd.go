package main

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/sifty-works/sifty-server/internal/db"
)

func cmdCatalogueCopy(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("catalogue-copy", flag.ContinueOnError)
	flags.SetOutput(stderr)

	var out string
	flags.StringVar(&out, "out", "", "new data folder to write (must not exist)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	var archive string
	if flags.NArg() > 0 {
		archive = flags.Arg(0)
		if err := flags.Parse(flags.Args()[1:]); err != nil {
			return err
		}
	}
	if archive == "" || out == "" || flags.NArg() > 0 {
		err := errors.New("usage: sifty catalogue-copy <backup archive> --out <new data folder>")
		fmt.Fprintln(stderr, err)
		return err
	}

	archive, err := filepath.Abs(archive)
	if err != nil {
		return fmt.Errorf("resolving the archive: %w", err)
	}
	out, err = filepath.Abs(out)
	if err != nil {
		return fmt.Errorf("resolving --out: %w", err)
	}

	if err := writeCatalogueCopy(archive, out); err != nil {
		fmt.Fprintln(stderr, err)
		return err
	}
	fmt.Fprintf(stdout, "Catalogue copy written to %s\n", out)
	return nil
}

func writeCatalogueCopy(archive, out string) error {
	if _, err := os.Lstat(out); err == nil {
		return fmt.Errorf("%s already exists; nothing was written.", out)
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("Cannot check %s: %w", out, err)
	}

	tmp, err := os.MkdirTemp("", "sifty-catalogue-copy-")
	if err != nil {
		return fmt.Errorf("Cannot make a temporary folder: %w", err)
	}
	defer os.RemoveAll(tmp)

	if err := extractKept(archive, tmp); err != nil {
		return fmt.Errorf("Cannot use the archive %s: %w", archive, err)
	}

	if err := os.Mkdir(out, 0700); err != nil {
		if os.IsExist(err) {
			return fmt.Errorf("%s already exists; nothing was written.", out)
		}
		return fmt.Errorf("Cannot make %s: %w", out, err)
	}
	if err := fillCatalogueCopy(tmp, out); err != nil {
		os.RemoveAll(out)
		return fmt.Errorf("Catalogue copy of %s failed: %w", archive, err)
	}
	return nil
}

func fillCatalogueCopy(tmp, out string) error {
	if err := db.CopyShared(filepath.Join(tmp, dbFileName), filepath.Join(out, dbFileName)); err != nil {
		return err
	}
	for _, name := range []string{settingsFileName, sitesFileName} {
		src := filepath.Join(tmp, name)
		if _, err := os.Stat(src); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return err
		}
		dst := filepath.Join(out, name)
		if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
			return err
		}
		if err := copyPlainFile(src, dst); err != nil {
			return fmt.Errorf("copying %s: %w", name, err)
		}
	}
	return nil
}

func copyPlainFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, in); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func extractKept(archive, tmp string) error {
	file, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer file.Close()
	gz, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)

	kept := map[string]bool{
		dbFileName:                      true,
		settingsFileName:                true,
		filepath.ToSlash(sitesFileName): true,
	}
	sawDatabase := false
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		name, err := archiveName(hdr.Name)
		if err != nil {
			return err
		}
		if name == filesDirName || strings.HasPrefix(name, filesDirName+"/") {
			continue
		}
		if !kept[name] {
			return fmt.Errorf("the entry %q is not one the archive of a backup holds", hdr.Name)
		}
		if hdr.Typeflag != tar.TypeReg {
			return fmt.Errorf("the entry %q is not a plain file", hdr.Name)
		}
		dst := filepath.Join(tmp, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
			return err
		}
		f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return fmt.Errorf("the entry %q: %w", hdr.Name, err)
		}
		if _, err := io.Copy(f, tr); err != nil {
			f.Close()
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
		if name == dbFileName {
			sawDatabase = true
		}
	}
	if !sawDatabase {
		return fmt.Errorf("it holds no %s", dbFileName)
	}
	return nil
}

func archiveName(raw string) (string, error) {
	if raw == "" || strings.HasPrefix(raw, "/") || strings.Contains(raw, `\`) {
		return "", fmt.Errorf("the entry %q has a name that is not inside the folder", raw)
	}
	for _, part := range strings.Split(raw, "/") {
		if part == ".." {
			return "", fmt.Errorf("the entry %q has a name that leaves the folder", raw)
		}
	}
	name := path.Clean(raw)
	if name == "." || name == ".." || strings.HasPrefix(name, "../") || strings.HasPrefix(name, "/") {
		return "", fmt.Errorf("the entry %q has a name that is not inside the folder", raw)
	}
	return name, nil
}
