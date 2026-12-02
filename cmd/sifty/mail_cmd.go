package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/sifty-works/sifty-server/internal/mail"
	"github.com/sifty-works/sifty-server/internal/models"
)

var newMailSender = func(addr mail.Address) mail.Sender {
	return mail.New(addr)
}

func cmdMail(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) != 2 || args[0] != "test" {
		fmt.Fprintln(stderr, "usage: sifty mail test <address>")
		return fmt.Errorf("usage: sifty mail test <address>")
	}
	to := args[1]

	secrets, err := models.OpenCredentials(os.Getenv("CREDENTIALS_DIRECTORY"))
	if err != nil {
		fmt.Fprintln(stderr, err)
		return err
	}

	rawURL := secrets.Get("MAIL_URL")
	if rawURL == "" {
		fmt.Fprintln(stderr, "Mail is not set up.")
		return fmt.Errorf("mail is not set up")
	}

	addr, err := mail.ParseURL(rawURL)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return err
	}

	password := addr.Password()
	fail := func(e error) error {
		msg := e.Error()
		if password != "" {
			msg = strings.ReplaceAll(msg, password, "***")
		}
		fmt.Fprintln(stderr, msg)
		return fmt.Errorf("%s", msg)
	}

	sender := newMailSender(addr)
	const mailText = "Sifty can send mail."
	if err := sender.Send(ctx, to, mailText, mailText); err != nil {
		return fail(err)
	}

	fmt.Fprintln(stdout, "Mail sent.")
	return nil
}
