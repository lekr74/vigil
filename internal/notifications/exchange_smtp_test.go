package notifications

import (
	"bufio"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"net/textproto"
	"net/url"
	"strings"
	"testing"
	"time"
)

type exchangeSMTPTranscript struct {
	commands          []string
	message           []byte
	tls               bool
	plaintextEnvelope bool
}

func fakeExchangeSMTP(t *testing.T, mode string) (string, <-chan exchangeSMTPTranscript, *x509.CertPool) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var tlsConfig *tls.Config
	var roots *x509.CertPool
	if mode == "untrustedTLS" || mode == "trustedTLS" {
		certServer := httptest.NewTLSServer(http.NotFoundHandler())
		tlsConfig = certServer.TLS.Clone()
		roots = x509.NewCertPool()
		roots.AddCert(certServer.Certificate())
		certServer.Close()
	}
	transcript := make(chan exchangeSMTPTranscript, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		var captured exchangeSMTPTranscript
		defer func() { transcript <- captured }()
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
		reader := textproto.NewReader(bufio.NewReader(conn))
		fmt.Fprint(conn, "220 localhost test SMTP\r\n")
		for {
			line, err := reader.ReadLine()
			if err != nil {
				return
			}
			captured.commands = append(captured.commands, line)
			switch {
			case strings.HasPrefix(line, "EHLO "):
				if !captured.tls && (mode == "rejectTLS" || mode == "untrustedTLS" || mode == "trustedTLS") {
					fmt.Fprint(conn, "250-localhost\r\n250 STARTTLS\r\n")
				} else {
					fmt.Fprint(conn, "250 localhost\r\n")
				}
			case line == "STARTTLS":
				if mode == "rejectTLS" {
					fmt.Fprint(conn, "454 TLS unavailable\r\n")
				} else {
					fmt.Fprint(conn, "220 Start TLS\r\n")
					secure := tls.Server(conn, tlsConfig)
					if err := secure.Handshake(); err != nil {
						return
					}
					captured.tls = true
					conn = secure
					reader = textproto.NewReader(bufio.NewReader(conn))
				}
			case strings.HasPrefix(line, "MAIL FROM:"):
				captured.plaintextEnvelope = !captured.tls
				fmt.Fprint(conn, "250 sender accepted\r\n")
			case strings.HasPrefix(line, "RCPT TO:"):
				if mode == "rejectRecipient" {
					fmt.Fprint(conn, "550 recipient refused\r\n")
				} else {
					fmt.Fprint(conn, "250 recipient accepted\r\n")
				}
			case line == "DATA":
				fmt.Fprint(conn, "354 Send message\r\n")
				captured.message, err = reader.ReadDotBytes()
				if err != nil {
					return
				}
				fmt.Fprint(conn, "250 message accepted\r\n")
			case line == "QUIT":
				fmt.Fprint(conn, "221 goodbye\r\n")
				return
			default:
				fmt.Fprint(conn, "500 unexpected command\r\n")
			}
		}
	}()
	t.Cleanup(func() {
		listener.Close()
		select {
		case <-done:
		case <-time.After(4 * time.Second):
			t.Error("fake SMTP did not terminate")
		}
	})
	return listener.Addr().String(), transcript, roots
}

func exchangeTestSMTPURL(host, encryption string) string {
	query := url.Values{
		"from": {"vigil@example.test"}, "fromname": {"Vigil é"},
		"to":   {"first@example.test, Second <second@example.test>"},
		"auth": {"None"}, "encryption": {encryption}, "subject": {"[Vigil] Exchange rétabli"},
	}
	return "smtp://" + host + "/?" + query.Encode()
}

func TestExchangeSMTPSuccess(t *testing.T) {
	host, transcript, _ := fakeExchangeSMTP(t, "plain")
	message := strings.Repeat("Exchange rétabli : boîte disponible.\n", 6)
	errs := (&exchangeSender{}).Send([]string{exchangeTestSMTPURL(host, "None")}, message)
	if len(errs) != 1 || errs[0] != nil {
		t.Fatalf("SMTP delivery failed: %v", errs)
	}
	captured := <-transcript
	for _, command := range []string{"MAIL FROM:<vigil@example.test>", "RCPT TO:<first@example.test>", "RCPT TO:<second@example.test>", "DATA", "QUIT"} {
		if !strings.Contains(strings.Join(captured.commands, "\n"), command) {
			t.Errorf("missing SMTP command %q: %v", command, captured.commands)
		}
	}
	parsed, err := mail.ReadMessage(strings.NewReader(string(captured.message)))
	if err != nil {
		t.Fatal(err)
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(parsed.Header.Get("Subject"))
	if err != nil || subject != "[Vigil] Exchange rétabli" {
		t.Fatalf("unexpected subject %q, error %v", subject, err)
	}
	if _, err := mail.ParseDate(parsed.Header.Get("Date")); err != nil {
		t.Fatalf("invalid message date: %v", err)
	}
	if parsed.Header.Get("Message-ID") == "" || parsed.Header.Get("MIME-Version") != "1.0" || parsed.Header.Get("Content-Transfer-Encoding") != "base64" {
		t.Fatalf("missing MIME headers: %v", parsed.Header)
	}
	body, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, parsed.Body))
	if err != nil || string(body) != message {
		t.Fatalf("UTF-8 body changed: %q, error %v", body, err)
	}
}

func TestExchangeSMTPExplicitSubject(t *testing.T) {
	host, transcript, _ := fakeExchangeSMTP(t, "plain")
	subject := "[Vigil] Exchange — EX5 → EX4 : connexion rétablie"
	message := "Sujet : " + subject + "\n\nEX5 peut de nouveau joindre EX4.\n"
	if err := sendExchangeSMTP(exchangeTestSMTPURL(host, "None"), message); err != nil {
		t.Fatal(err)
	}
	captured := <-transcript
	parsed, err := mail.ReadMessage(strings.NewReader(string(captured.message)))
	if err != nil {
		t.Fatal(err)
	}
	actual, err := new(mime.WordDecoder).DecodeHeader(parsed.Header.Get("Subject"))
	if err != nil || actual != subject {
		t.Fatalf("explicit subject must override URL subject: %q, %v", actual, err)
	}
	body, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, parsed.Body))
	if err != nil || string(body) != "EX5 peut de nouveau joindre EX4.\n" {
		t.Fatalf("unexpected message body: %q, %v", body, err)
	}
}

func TestExchangeSMTPSubjectCompatibilityAndSafety(t *testing.T) {
	for _, test := range []struct {
		name, message, subject, body string
	}{
		{"legacy", "Vigil — changements Exchange\nDétail", "configured subject", "Vigil — changements Exchange\nDétail"},
		{"nested prefix", "Détail\nSujet : keep in body", "configured subject", "Détail\nSujet : keep in body"},
		{"blank prefix", "Sujet : \r\n\nDétail", "configured subject", "Sujet : \r\n\nDétail"},
		{"CRLF", "Sujet : Rétabli\r\n\r\nDétail\r\n", "Rétabli", "Détail\r\n"},
		{"controls", "Sujet : EX5\x00\t\u202e→ EX4\rBcc: ignored\n\nDétail", "EX5 → EX4 Bcc: ignored", "Détail"},
		{"header injection", "Sujet : Exchange\nBcc: body@example.test\n\nDétail", "Exchange", "Bcc: body@example.test\n\nDétail"},
		{"long Unicode", "Sujet : " + strings.Repeat("é🔥", 100) + "\n\nDétail", strings.Repeat("é🔥", 79) + "é…", "Détail"},
	} {
		t.Run(test.name, func(t *testing.T) {
			cfg, err := parseExchangeSMTPURL(exchangeTestSMTPURL("localhost:25", "None"))
			if err != nil {
				t.Fatal(err)
			}
			cfg.subject = "configured subject"
			payload, err := exchangeSMTPMessage(cfg, test.message)
			if err != nil {
				t.Fatal(err)
			}
			parsed, err := mail.ReadMessage(strings.NewReader(string(payload)))
			if err != nil {
				t.Fatal(err)
			}
			subject, err := new(mime.WordDecoder).DecodeHeader(parsed.Header.Get("Subject"))
			if err != nil || subject != test.subject {
				t.Fatalf("subject = %q, want %q, error %v", subject, test.subject, err)
			}
			if parsed.Header.Get("Bcc") != "" || len(parsed.Header["Subject"]) != 1 {
				t.Fatal("message content injected an SMTP header")
			}
			body, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, parsed.Body))
			if err != nil || string(body) != test.body {
				t.Fatalf("body = %q, want %q, error %v", body, test.body, err)
			}
			for _, line := range strings.Split(strings.SplitN(string(payload), "\r\n\r\n", 2)[0], "\r\n") {
				if len(line) > 998 {
					t.Fatal("SMTP header exceeds the maximum line length")
				}
			}
		})
	}
}

func TestExchangeSMTPRejectRecipient(t *testing.T) {
	host, transcript, _ := fakeExchangeSMTP(t, "rejectRecipient")
	err := sendExchangeSMTP(exchangeTestSMTPURL(host, "None"), "test")
	if err == nil || !strings.Contains(err.Error(), "recipient rejected") {
		t.Fatalf("expected recipient rejection, got %v", err)
	}
	captured := <-transcript
	if len(captured.message) != 0 || strings.Contains(strings.Join(captured.commands, "\n"), "DATA") {
		t.Fatal("must not send DATA after recipient rejection")
	}
}

func TestExchangeSMTPRequiresVerifiedSTARTTLS(t *testing.T) {
	for _, mode := range []string{"missingTLS", "rejectTLS", "untrustedTLS"} {
		t.Run(mode, func(t *testing.T) {
			host, transcript, _ := fakeExchangeSMTP(t, mode)
			err := sendExchangeSMTP(exchangeTestSMTPURL(host, "StartTLS"), "test")
			if err == nil || !strings.Contains(err.Error(), "STARTTLS") {
				t.Fatalf("expected mandatory STARTTLS failure, got %v", err)
			}
			captured := <-transcript
			if strings.Contains(strings.Join(captured.commands, "\n"), "MAIL FROM:") || len(captured.message) != 0 {
				t.Fatal("TLS failure must never downgrade to plaintext delivery")
			}
		})
	}
}

func TestExchangeSMTPRejectsInvalidConfiguration(t *testing.T) {
	base := exchangeTestSMTPURL("localhost:25", "StartTLS")
	for name, rawURL := range map[string]string{
		"bad URL":       "smtp://[",
		"scheme":        strings.Replace(base, "smtp:", "https:", 1),
		"credentials":   strings.Replace(base, "smtp://", "smtp://user:secret@", 1),
		"auth":          strings.Replace(base, "auth=None", "auth=Plain", 1),
		"auth type":     base + "&authtype=Login",
		"no encryption": strings.Replace(base, "encryption=StartTLS", "", 1),
		"implicit TLS":  strings.Replace(base, "encryption=StartTLS", "encryption=TLS", 1),
		"bad port":      strings.Replace(base, "localhost:25", "localhost:99999", 1),
		"path":          strings.Replace(base, "/?", "/unexpected?", 1),
		"fragment":      base + "#fragment",
		"duplicate":     base + "&subject=second",
		"query escape":  base + "&subject=%GG",
		"subject CRLF":  strings.Replace(base, "subject=", "subject=%0D%0ABcc%3Aevil%40example.test", 1),
		"from CRLF":     strings.Replace(base, "from=", "from=%0D%0A", 1),
		"name CRLF":     strings.Replace(base, "fromname=", "fromname=%0D%0A", 1),
		"to CRLF":       strings.Replace(base, "to=", "to=%0D%0A", 1),
		"invalid from":  strings.Replace(base, "from=vigil%40example.test", "from=invalid", 1),
		"invalid to":    strings.Replace(base, "to=", "to=invalid%3B", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := parseExchangeSMTPURL(rawURL); err == nil {
				t.Fatal("invalid SMTP configuration accepted")
			}
		})
	}
}

func TestExchangeSMTPVerifiedSTARTTLSSuccess(t *testing.T) {
	host, transcript, roots := fakeExchangeSMTP(t, "trustedTLS")
	cfg, err := parseExchangeSMTPURL(exchangeTestSMTPURL(host, "StartTLS"))
	if err != nil {
		t.Fatal(err)
	}
	message := "Exchange disponible après connexion TLS vérifiée."
	if err := deliverExchangeSMTP(cfg, message, roots); err != nil {
		t.Fatal(err)
	}
	captured := <-transcript
	if !captured.tls || captured.plaintextEnvelope {
		t.Fatalf("delivery must follow verified TLS: %+v", captured)
	}
	parsed, err := mail.ReadMessage(strings.NewReader(string(captured.message)))
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, parsed.Body))
	if err != nil || string(body) != message {
		t.Fatalf("unexpected TLS message %q, error %v", body, err)
	}
	commands := strings.Join(captured.commands, "\n")
	if strings.Index(commands, "STARTTLS") >= strings.Index(commands, "MAIL FROM:") || !strings.Contains(commands, "QUIT") {
		t.Fatalf("unexpected SMTP command sequence: %v", captured.commands)
	}
}

func TestExchangeSMTPTrustedCAStillRequiresCorrectHostname(t *testing.T) {
	host, transcript, roots := fakeExchangeSMTP(t, "trustedTLS")
	cfg, err := parseExchangeSMTPURL(exchangeTestSMTPURL(host, "StartTLS"))
	if err != nil {
		t.Fatal(err)
	}
	// Keep the actual TCP endpoint local; validate against a mismatched identity.
	cfg.host = "wrong.example.test"
	err = deliverExchangeSMTP(cfg, "must not be sent", roots)
	if err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Fatalf("expected TLS hostname rejection, got %v", err)
	}
	captured := <-transcript
	if strings.Contains(strings.Join(captured.commands, "\n"), "MAIL FROM:") || len(captured.message) != 0 {
		t.Fatal("hostname failure must prevent SMTP delivery")
	}
}

func TestValidateExchangeSMTPURL(t *testing.T) {
	// A reserved domain demonstrates that validation needs neither DNS nor SMTP.
	if err := ValidateExchangeSMTPURL(exchangeTestSMTPURL("relay.example.invalid:26", "StartTLS")); err != nil {
		t.Fatalf("valid configuration rejected: %v", err)
	}
	for _, raw := range []string{
		"smtp://user:private-password@example.invalid/?encryption=StartTLS",
		"smtp://user:private-password@[",
	} {
		err := ValidateExchangeSMTPURL(raw)
		if err == nil {
			t.Fatal("invalid configuration accepted")
		}
		if strings.Contains(err.Error(), "private-password") || strings.Contains(err.Error(), raw) {
			t.Fatalf("validation error disclosed the URL: %v", err)
		}
	}
}
