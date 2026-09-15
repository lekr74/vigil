package notifications

import (
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// exchangeSender implements the SMTP subset used by the Exchange monitor.
// Every connection, including TLS negotiation and shutdown, has a deadline.
type exchangeSender struct{}

var _ Sender = (*exchangeSender)(nil)

func (s *exchangeSender) Send(urls []string, message string) []error {
	errs := make([]error, len(urls))
	for i, rawURL := range urls {
		errs[i] = sendExchangeSMTP(rawURL, message)
	}
	return errs
}

type exchangeSMTPConfig struct {
	host, address string
	from          *mail.Address
	to            []*mail.Address
	subject       string
	startTLS      bool
}

// ValidateExchangeSMTPURL checks configuration without opening a connection.
// Errors never contain the raw URL or supplied credentials.
func ValidateExchangeSMTPURL(rawURL string) error {
	_, err := parseExchangeSMTPURL(rawURL)
	return err
}

func parseExchangeSMTPURL(rawURL string) (*exchangeSMTPConfig, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		// url.Parse errors can contain the URL, including supplied credentials.
		return nil, fmt.Errorf("invalid Exchange SMTP URL")
	}
	if u.Scheme != "smtp" || u.Opaque != "" {
		return nil, fmt.Errorf("Exchange notifications support only smtp URLs")
	}
	if u.User != nil {
		return nil, fmt.Errorf("Exchange SMTP credentials are not supported")
	}
	if u.Hostname() == "" || (u.Path != "" && u.Path != "/") || u.Fragment != "" {
		return nil, fmt.Errorf("invalid Exchange SMTP host, path or fragment")
	}
	port := u.Port()
	if port == "" {
		port = "25"
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return nil, fmt.Errorf("invalid Exchange SMTP port")
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return nil, fmt.Errorf("invalid Exchange SMTP query")
	}
	for key, values := range query {
		switch key {
		case "from", "fromname", "to", "auth", "encryption", "subject":
		default:
			return nil, fmt.Errorf("unsupported Exchange SMTP option %q", key)
		}
		if len(values) != 1 || strings.ContainsAny(values[0], "\r\n\x00") {
			return nil, fmt.Errorf("invalid Exchange SMTP option %q", key)
		}
	}
	if auth := query.Get("auth"); auth != "" && !strings.EqualFold(auth, "None") {
		return nil, fmt.Errorf("Exchange SMTP supports only auth=None")
	}
	var startTLS bool
	switch strings.ToLower(query.Get("encryption")) {
	case "starttls":
		startTLS = true
	case "none":
		// Plaintext must be explicitly selected; never silently downgrade TLS.
	default:
		return nil, fmt.Errorf("Exchange SMTP requires encryption=StartTLS or explicit encryption=None")
	}
	from, err := mail.ParseAddress(query.Get("from"))
	if err != nil {
		return nil, fmt.Errorf("invalid Exchange SMTP from address")
	}
	if strings.ContainsAny(from.Address, "\r\n\x00") {
		return nil, fmt.Errorf("invalid Exchange SMTP from address")
	}
	if name := query.Get("fromname"); name != "" {
		from.Name = name
	}
	to, err := mail.ParseAddressList(query.Get("to"))
	if err != nil || len(to) == 0 {
		return nil, fmt.Errorf("invalid Exchange SMTP recipient list")
	}
	for _, recipient := range to {
		if strings.ContainsAny(recipient.Address, "\r\n\x00") {
			return nil, fmt.Errorf("invalid Exchange SMTP recipient address")
		}
	}
	subject := query.Get("subject")
	if subject == "" {
		subject = "[Vigil] Exchange monitoring"
	}
	return &exchangeSMTPConfig{
		host: u.Hostname(), address: net.JoinHostPort(u.Hostname(), port),
		from: from, to: to, subject: subject, startTLS: startTLS,
	}, nil
}

func exchangeSMTPMessage(cfg *exchangeSMTPConfig, message string) ([]byte, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return nil, fmt.Errorf("create Exchange email ID: %w", err)
	}
	recipients := make([]string, len(cfg.to))
	for i, recipient := range cfg.to {
		recipients[i] = recipient.String()
	}
	subject, message := exchangeSMTPSubject(message, cfg.subject)
	var body strings.Builder
	fmt.Fprintf(&body, "Date: %s\r\n", time.Now().Format(time.RFC1123Z))
	fmt.Fprintf(&body, "Message-ID: <%s@vigil.local>\r\n", hex.EncodeToString(id[:]))
	fmt.Fprintf(&body, "From: %s\r\nTo: %s\r\n", cfg.from.String(), strings.Join(recipients, ", "))
	fmt.Fprintf(&body, "Subject: %s\r\n", exchangeSMTPSubjectHeader(subject))
	body.WriteString("MIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: base64\r\n\r\n")
	encoded := base64.StdEncoding.EncodeToString([]byte(message))
	for len(encoded) > 76 {
		body.WriteString(encoded[:76] + "\r\n")
		encoded = encoded[76:]
	}
	body.WriteString(encoded + "\r\n")
	return []byte(body.String()), nil
}

// The Exchange formatter can supply a per-notification subject explicitly.
// Unprefixed messages retain their configured subject and complete body.
func exchangeSMTPSubject(message, fallback string) (string, string) {
	first, rest, _ := strings.Cut(message, "\n")
	const prefix = "Sujet : "
	if !strings.HasPrefix(first, prefix) {
		return fallback, message
	}
	subject := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.IsSpace(r) {
			return ' '
		}
		return r
	}, strings.TrimPrefix(first, prefix))
	subject = strings.Join(strings.Fields(subject), " ")
	if subject == "" {
		return fallback, message
	}
	if runes := []rune(subject); len(runes) > 160 {
		subject = string(runes[:159]) + "…"
	}
	rest = strings.TrimPrefix(rest, "\r\n")
	rest = strings.TrimPrefix(rest, "\n")
	return subject, rest
}

func exchangeSMTPSubjectHeader(subject string) string {
	encoded := mime.QEncoding.Encode("UTF-8", subject)
	// QEncoding separates long Unicode subjects into encoded words. Fold only
	// at those boundaries, preserving the decoded subject without long headers.
	if strings.HasPrefix(encoded, "=?UTF-8?") {
		return strings.ReplaceAll(encoded, "?= =?", "?=\r\n\t=?")
	}
	return encoded
}

func sendExchangeSMTP(rawURL, message string) error {
	cfg, err := parseExchangeSMTPURL(rawURL)
	if err != nil {
		return err
	}
	return deliverExchangeSMTP(cfg, message, nil)
}

// Production uses the system trust store (nil). Tests can supply a local CA
// without changing global TLS state or disabling certificate/hostname checks.
func deliverExchangeSMTP(cfg *exchangeSMTPConfig, message string, roots *x509.CertPool) error {
	payload, err := exchangeSMTPMessage(cfg, message)
	if err != nil {
		return err
	}
	conn, err := (&net.Dialer{Timeout: 10 * time.Second}).Dial("tcp", cfg.address)
	if err != nil {
		return fmt.Errorf("connect Exchange SMTP: %w", err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(30 * time.Second)); err != nil {
		return fmt.Errorf("set Exchange SMTP deadline: %w", err)
	}
	client, err := smtp.NewClient(conn, cfg.host)
	if err != nil {
		return fmt.Errorf("Exchange SMTP greeting: %w", err)
	}
	defer client.Close()
	if cfg.startTLS {
		if ok, _ := client.Extension("STARTTLS"); !ok {
			return fmt.Errorf("Exchange SMTP requires STARTTLS but the server does not advertise it")
		}
		if err := client.StartTLS(&tls.Config{ServerName: cfg.host, MinVersion: tls.VersionTLS12, RootCAs: roots}); err != nil {
			return fmt.Errorf("Exchange SMTP STARTTLS failed: %w", err)
		}
	}
	if err := client.Mail(cfg.from.Address); err != nil {
		return fmt.Errorf("Exchange SMTP sender rejected: %w", err)
	}
	for _, recipient := range cfg.to {
		if err := client.Rcpt(recipient.Address); err != nil {
			return fmt.Errorf("Exchange SMTP recipient rejected: %w", err)
		}
	}
	writer, err := client.Data()
	if err != nil {
		return fmt.Errorf("Exchange SMTP DATA rejected: %w", err)
	}
	if _, err := writer.Write(payload); err != nil {
		return fmt.Errorf("write Exchange SMTP message: %w", err)
	}
	if err := writer.Close(); err != nil {
		return fmt.Errorf("Exchange SMTP message rejected: %w", err)
	}
	// DATA acceptance is the delivery acknowledgement. A failure of QUIT must
	// not make the monitor retry an already accepted notification.
	_ = client.Quit()
	return nil
}
