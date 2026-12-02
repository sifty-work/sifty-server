package mail_test

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/mail"
)

func TestTheAdapterRefusesToSendWithoutTLS(t *testing.T) {
	t.Run("smtp:// refused at read", func(t *testing.T) {
		if _, err := mail.ParseURL("smtp://u:p@host:25?from=x@example.com"); err == nil {
			t.Fatal("want error")
		}
	})
	t.Run("untrusted cert fails with CertificateVerificationError", func(t *testing.T) {
		ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		t.Cleanup(ts.Close)
		h, p, _ := net.SplitHostPort(ts.Listener.Addr().String())
		addr, err := mail.ParseURL("smtps://u:p@" + h + ":" + p + "?from=x@example.com")
		if err != nil {
			t.Fatal(err)
		}
		s := mail.New(addr)
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		t.Cleanup(cancel)
		err = s.Send(ctx, "to@example.com", "Subject", "Body")
		var certErr *tls.CertificateVerificationError
		if !errors.As(err, &certErr) {
			t.Errorf("want *tls.CertificateVerificationError, got %T: %v", err, err)
		}
	})
	t.Run("CR or LF refused before connection", func(t *testing.T) {
		addr, _ := mail.ParseURL("smtps://u:p@host:465?from=x@example.com")
		s := mail.New(addr)
		ctx := context.Background()
		cases := [][]string{
			{"to\r\nBcc: evil@example.com", "Subject"},
			{"to@example.com", "Subject\nBcc: evil@example.com"},
		}
		for _, c := range cases {
			err := s.Send(ctx, c[0], c[1], "text")
			if !errors.Is(err, mail.ErrHeaderLine) {
				t.Errorf("Send(%q, %q): want ErrHeaderLine, got %v", c[0], c[1], err)
			}
		}
	})
}
