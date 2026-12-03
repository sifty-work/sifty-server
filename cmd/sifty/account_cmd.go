package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sifty-works/sifty-server/internal/auth"
	"github.com/sifty-works/sifty-server/internal/db"
	"golang.org/x/term"
)

func cmdAccount(ctx context.Context, args []string, stdout, stderr io.Writer) (err error) {
	defer func() {
		if err != nil {
			fmt.Fprintln(stderr, err)
		}
	}()
	usage := errors.New("usage: sifty account add|password [--data-dir <folder>] <login>")
	if len(args) == 0 || args[0] != "add" && args[0] != "password" {
		return usage
	}
	flags, err := parseServeFlags(args[1:])
	if err != nil || len(flags.rest) != 1 {
		return usage
	}
	login := flags.rest[0]
	password, err := askPassword(stderr)
	if err != nil {
		return err
	}
	dir, err := filepath.Abs(resolveDataDir(flags.dataDir))
	if err == nil {
		err = os.MkdirAll(dir, 0700)
	}
	if err != nil {
		return err
	}
	database, err := db.OpenCurrent(filepath.Join(dir, dbFileName), db.Migrations)
	if err != nil {
		return err
	}
	defer database.Close()
	store := auth.New(database, time.Now)
	done := "Account " + login + " made."
	if args[0] == "password" {
		done, err = "Password of "+login+" changed; its sessions are ended.", store.SetPassword(ctx, login, password)
	} else {
		_, err = store.Add(ctx, login, password)
	}
	if err != nil {
		return err
	}
	fmt.Fprintln(stdout, done)
	return nil
}

func askPassword(prompts io.Writer) (string, error) {
	fd, lines := int(os.Stdin.Fd()), bufio.NewReader(os.Stdin)
	next := func(prompt string) (string, error) {
		if term.IsTerminal(fd) {
			fmt.Fprint(prompts, prompt)
			typed, err := term.ReadPassword(fd)
			fmt.Fprintln(prompts)
			return string(typed), err
		}
		line, err := lines.ReadString('\n')
		if line == "" && err != nil {
			return "", errors.New("Give the password twice, one entry per line.")
		}
		return strings.TrimRight(line, "\r\n"), nil
	}
	var entries [2]string
	for i, prompt := range []string{"Password: ", "Password again: "} {
		var err error
		if entries[i], err = next(prompt); err != nil {
			return "", err
		}
	}
	if entries[0] != entries[1] {
		return "", errors.New("The two entries differ.")
	}
	return entries[0], nil
}
