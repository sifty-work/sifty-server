package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sifty-works/sifty-server/internal/mail"
)

type fakeSender struct {
	err error
	to  []string
}

func (f *fakeSender) Send(_ context.Context, to, _, _ string) error {
	f.to = append(f.to, to)
	return f.err
}

func TestTheMailCommandNeverPrintsTheMailPassword(t *testing.T) {
	const pass = "s3cr3t-pass-invented"
	for _, row := range []struct {
		name       string
		url        string
		fakeErr    error
		wantSent   int
		wantMasked bool
	}{
		{"bad port", "smtps://user:" + pass + "@host:badport?from=no-reply@example.com", nil, 0, false},
		{"send error", "smtps://user:" + pass + "@host:465?from=no-reply@example.com", fmt.Errorf("failed with %s", pass), 1, true},
		{"success", "smtps://user:" + pass + "@host:465?from=no-reply@example.com", nil, 1, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "sifty.MAIL_URL"), []byte(row.url+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("CREDENTIALS_DIRECTORY", dir)
			f := &fakeSender{err: row.fakeErr}
			orig := newMailSender
			newMailSender = func(mail.Address) mail.Sender { return f }
			t.Cleanup(func() { newMailSender = orig })
			var stdout, stderr bytes.Buffer
			run(context.Background(), []string{"mail", "test", "user@example.com"}, &stdout, &stderr)
			for name, s := range map[string]string{"stdout": stdout.String(), "stderr": stderr.String()} {
				if strings.Contains(s, pass) {
					t.Errorf("%s contains the password", name)
				}
			}
			if got := len(f.to); got != row.wantSent {
				t.Errorf("Sent: got %d, want %d", got, row.wantSent)
			}
			if row.wantMasked && !strings.Contains(stderr.String(), "***") {
				t.Errorf("stderr does not contain masked password marker")
			}
		})
	}
}
