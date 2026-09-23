package plugins

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/asrinfopro/vigil/internal/activechecks"
)

func autodiscoverSettingsFixture() string {
	return `<Autodiscover xmlns="` + autodiscoverRootNS + `"><Response xmlns="` + autodiscoverSettingsNS + `"><Account><AccountType>email</AccountType><Action>settings</Action><Protocol><Type>EXCH</Type><ASUrl>https://mail.example.test/EWS/Exchange.asmx</ASUrl></Protocol></Account></Response></Autodiscover>`
}
func autodiscoverConfigFixture() AutodiscoverConfig {
	return AutodiscoverConfig{Username: `EXAMPLE\probe`, Password: "secret-password-unique", Email: "monitor&xml@example.test", AuthMethod: "basic", TimeoutSeconds: 2, InsecureSkipVerify: true}
}
func autodiscoverConfigJSON(t *testing.T, c AutodiscoverConfig) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
func assertAutodiscoverSafe(t *testing.T, r *activechecks.CheckResult) {
	t.Helper()
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"secret-password-unique", "monitor&xml", "secret-response-content", "private-endpoint.example", "EXAMPLE", "<Autodiscover"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("result leaked fixture sensitive value %q", secret)
		}
	}
	if r.Error != nil {
		t.Fatal("result retained an uncontrolled error")
	}
	if _, ok := r.Details["Body"]; ok {
		t.Fatal("response body stored in result")
	}
}
func TestAutodiscoverRequestAndValidResponse(t *testing.T) {
	for _, version := range []string{"", "4"} {
		t.Run(version, func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if r.Method != "POST" || r.URL.Path != autodiscoverPath {
					t.Errorf("unexpected method or path: %s %s", r.Method, r.URL.Path)
				}
				user, password, ok := r.BasicAuth()
				if !ok || user != autodiscoverConfigFixture().Username || password != autodiscoverConfigFixture().Password {
					t.Error("incorrect Basic authentication")
				}
				if r.Header.Get("Cookie") != "" {
					t.Error("unexpected OWA/session cookies")
				}
				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
				}
				root, err := parseAutodiscoverXML(body)
				if err != nil {
					t.Error(err)
					return
				}
				if root.name.Space != autodiscoverRequestNS || root.name.Local != "Autodiscover" {
					t.Error("request namespace invalid")
				}
				reqs := root.childrenNamed("Request", autodiscoverRequestNS)
				if len(reqs) != 1 || reqs[0].singleText("EMailAddress", autodiscoverRequestNS) != autodiscoverConfigFixture().Email || reqs[0].singleText("AcceptableResponseSchema", autodiscoverRequestNS) != autodiscoverSettingsNS {
					t.Error("request body invalid or email not XML escaped")
				}
				w.Header().Set("Set-Cookie", "session=secret-response-content")
				fmt.Fprint(w, autodiscoverSettingsFixture())
			}))
			defer server.Close()
			result, err := (&AutodiscoverPlugin{ipVersion: version}).Execute(context.Background(), server.URL, autodiscoverConfigJSON(t, autodiscoverConfigFixture()))
			if err != nil {
				t.Fatal(err)
			}
			if result.Status != activechecks.StatusUp || result.Details["Stage"] != "autodiscover" || result.Details["Status"] != 200 || result.Details["AutodiscoverValid"] != true {
				t.Fatalf("unexpected result: %+v", result)
			}
			if requests.Load() != 1 {
				t.Fatalf("made %d requests, expected one POX request", requests.Load())
			}
			if result.Latency <= 0 || result.Details["ResponseTime"] == nil {
				t.Fatal("latency omitted")
			}
			assertAutodiscoverSafe(t, result)
		})
	}
}
func TestAutodiscoverResponseValidation(t *testing.T) {
	good := autodiscoverSettingsFixture()
	cases := map[string]string{
		"html login":               `<html><form>secret-response-content</form></html>`,
		"missing root namespace":   strings.Replace(good, ` xmlns="`+autodiscoverRootNS+`"`, "", 1),
		"wrong response namespace": strings.ReplaceAll(good, autodiscoverSettingsNS, "urn:untrusted"),
		"wrong account namespace":  strings.Replace(good, "<Account>", `<Account xmlns="urn:untrusted">`, 1),
		"wrong action":             strings.Replace(good, "<Action>settings</Action>", "<Action>redirectAddr</Action>", 1),
		"duplicate action":         strings.Replace(good, "</Action>", "</Action><Action>settings</Action>", 1),
		"missing account":          `<Autodiscover xmlns="` + autodiscoverRootNS + `"><Response xmlns="` + autodiscoverSettingsNS + `"/></Autodiscover>`,
		"missing endpoint":         strings.Replace(good, "ASUrl", "OtherUrl", -1),
		"insecure endpoint":        strings.Replace(good, "https://mail.example.test", "http://mail.example.test", 1),
		"relative endpoint":        strings.Replace(good, "https://mail.example.test", "", 1),
		"credential endpoint":      strings.Replace(good, "https://mail.example.test", "https://user:secret-password-unique@mail.example.test", 1),
		"wrong protocol":           strings.Replace(good, "EXCH", "IMAP", 1),
		"framework error":          `<Autodiscover xmlns="` + autodiscoverRootNS + `"><Response><Error><ErrorCode>600</ErrorCode><Message>secret-response-content</Message></Error></Response></Autodiscover>`,
		"account error":            strings.Replace(good, "</Account>", "<Error><ErrorCode>500</ErrorCode></Error></Account>", 1),
		"error alongside settings": strings.Replace(good, "</Response>", "<Error>secret-response-content</Error></Response>", 1),
		"XML redirect":             strings.Replace(good, "</Account>", "<RedirectUrl>https://private-endpoint.example/secret-response-content</RedirectUrl></Account>", 1),
		"duplicate document":       good + good,
		"trailing non XML":         good + "secret-response-content",
		"malformed":                good[:len(good)-10],
		"DTD":                      `<!DOCTYPE Autodiscover [<!ENTITY x SYSTEM "file:///secret-response-content">]>` + good,
		"deep XML":                 strings.Repeat("<a>", 40) + strings.Repeat("</a>", 40),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) }))
			defer server.Close()
			result, err := NewAutodiscoverPlugin().Execute(context.Background(), server.URL, autodiscoverConfigJSON(t, autodiscoverConfigFixture()))
			if err != nil {
				t.Fatal(err)
			}
			if result.Status != activechecks.StatusDown || result.Details["Status"] != 200 || result.Details["Stage"] != "autodiscover" || result.Details["AutodiscoverValid"] != false {
				t.Fatalf("invalid XML reported healthy: %+v", result)
			}
			assertAutodiscoverSafe(t, result)
		})
	}
	for _, body := range []string{good, strings.ReplaceAll(good, "http://schemas.", "https://schemas."), strings.ReplaceAll(good, "ASUrl", "EwsUrl"), `<?xml version="1.0" encoding="utf-8"?>` + good + "\n<!-- comment -->"} {
		if err := validateAutodiscoverResponse([]byte(body)); err != nil {
			t.Fatalf("valid response rejected: %v", err)
		}
	}
}
func TestAutodiscoverHTTPStatusAndNoRedirects(t *testing.T) {
	var redirectRequests atomic.Int32
	sink := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirectRequests.Add(1)
		fmt.Fprint(w, autodiscoverSettingsFixture())
	}))
	defer sink.Close()
	for _, status := range []int{401, 403, 301, 302, 303, 307, 308, 404, 500, 503} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				w.Header().Set("Location", sink.URL+"/secret-response-content")
				w.WriteHeader(status)
				fmt.Fprint(w, "secret-response-content")
			}))
			defer server.Close()
			result, err := NewAutodiscoverPlugin().Execute(context.Background(), server.URL, autodiscoverConfigJSON(t, autodiscoverConfigFixture()))
			if err != nil {
				t.Fatal(err)
			}
			stage := "autodiscover"
			if status == 401 || status == 403 {
				stage = "authentication"
			}
			if result.Status != activechecks.StatusDown || result.Details["Status"] != status || result.Details["Stage"] != stage {
				t.Fatalf("unexpected failure result: %+v", result)
			}
			if requests.Load() != 1 || redirectRequests.Load() != 0 {
				t.Fatal("redirect followed or credentials retried")
			}
			assertAutodiscoverSafe(t, result)
		})
	}
}
func TestAutodiscoverTLSDefaultAndTransportCancellation(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, autodiscoverSettingsFixture()) }))
	defer server.Close()
	cfg := autodiscoverConfigFixture()
	cfg.InsecureSkipVerify = false
	result, err := NewAutodiscoverPlugin().Execute(context.Background(), server.URL, autodiscoverConfigJSON(t, cfg))
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != activechecks.StatusDown || result.Details["Stage"] != "transport" {
		t.Fatal("untrusted TLS certificate accepted by default")
	}
	assertAutodiscoverSafe(t, result)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result, err = NewAutodiscoverPlugin().Execute(ctx, server.URL, autodiscoverConfigJSON(t, autodiscoverConfigFixture()))
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != activechecks.StatusDown || result.Details["Status"] != 0 {
		t.Fatal("cancelled transport was not down")
	}
	assertAutodiscoverSafe(t, result)
}
func TestAutodiscoverResponseSizeAndReadTimeout(t *testing.T) {
	for _, oversized := range []bool{false, true} {
		t.Run(fmt.Sprint(oversized), func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if oversized {
					fmt.Fprint(w, strings.Repeat(" ", autodiscoverBodyLimit+1))
					return
				}
				w.WriteHeader(200)
				w.(http.Flusher).Flush()
				<-r.Context().Done()
			}))
			defer server.Close()
			cfg := autodiscoverConfigFixture()
			cfg.TimeoutSeconds = 1
			start := time.Now()
			result, err := NewAutodiscoverPlugin().Execute(context.Background(), server.URL, autodiscoverConfigJSON(t, cfg))
			if err != nil {
				t.Fatal(err)
			}
			if time.Since(start) > 3*time.Second || result.Status != activechecks.StatusDown || result.Details["Status"] != 200 {
				t.Fatalf("body read not bounded: %+v", result)
			}
			assertAutodiscoverSafe(t, result)
		})
	}
}
func TestAutodiscoverConfigurationAndTargetValidation(t *testing.T) {
	p := NewAutodiscoverPlugin()
	for _, change := range []func(*AutodiscoverConfig){func(c *AutodiscoverConfig) { c.Username = "" }, func(c *AutodiscoverConfig) { c.Password = "" }, func(c *AutodiscoverConfig) { c.Email = "Name <mail@example.test>" }, func(c *AutodiscoverConfig) { c.AuthMethod = "ntlm" }, func(c *AutodiscoverConfig) { c.TimeoutSeconds = -1 }, func(c *AutodiscoverConfig) { c.TimeoutSeconds = 121 }, func(c *AutodiscoverConfig) { c.Username = "user:invalid" }} {
		cfg := autodiscoverConfigFixture()
		change(&cfg)
		raw := autodiscoverConfigJSON(t, cfg)
		if p.Validate(raw) == nil {
			t.Fatal("invalid config accepted")
		}
		if _, err := p.Execute(context.Background(), "should-not-be-contacted.invalid", raw); err == nil {
			t.Fatal("invalid config executed")
		}
	}
	for _, target := range []string{"http://mail.example.test", "https://user:password@mail.example.test", "mail.example.test/owa/", "https://mail.example.test?x=secret", "https://mail.example.test/#fragment", "https://", "::1"} {
		if _, err := autodiscoverTarget(target); err == nil {
			t.Errorf("invalid target accepted: %s", target)
		}
	}
	for _, target := range []string{"mail.example.test", "mail.example.test:444", "https://mail.example.test/", "https://mail.example.test/autodiscover/autodiscover.xml", "[::1]:443"} {
		u, err := autodiscoverTarget(target)
		if err != nil || u.Path != autodiscoverPath {
			t.Errorf("valid target rejected: %s", target)
		}
	}
	for _, seconds := range []int{0, 1, 120} {
		c := autodiscoverConfigFixture()
		c.TimeoutSeconds = seconds
		c.AuthMethod = ""
		if p.Validate(autodiscoverConfigJSON(t, c)) != nil {
			t.Fatal("valid defaults rejected")
		}
	}
}
func TestAutodiscoverRegistryAndIPv6(t *testing.T) {
	for _, kind := range []string{"autodiscover", "autodiscover4", "autodiscover6"} {
		p, ok := activechecks.Get(kind)
		if !ok || p.Type() != kind {
			t.Fatalf("missing distinct plugin %s", kind)
		}
		if _, ok := p.(*ExchangePlugin); ok {
			t.Fatal("Autodiscover aliases OWA")
		}
		var cfg AutodiscoverConfig
		if json.Unmarshal(p.DefaultConfig(), &cfg) != nil || cfg.InsecureSkipVerify || cfg.AuthMethod != "basic" {
			t.Fatal("unsafe defaults")
		}
	}
	listener, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skip("IPv6 loopback unavailable")
	}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, autodiscoverSettingsFixture()) }))
	server.Listener.Close()
	server.Listener = listener
	server.StartTLS()
	defer server.Close()
	cfg := autodiscoverConfigJSON(t, autodiscoverConfigFixture())
	result, err := NewAutodiscover6Plugin().Execute(context.Background(), server.URL, cfg)
	if err != nil || result.Status != activechecks.StatusUp {
		t.Fatalf("IPv6 execution failed: %+v %v", result, err)
	}
	result, err = NewAutodiscover4Plugin().Execute(context.Background(), server.URL, cfg)
	if err != nil || result.Status != activechecks.StatusDown {
		t.Fatal("IPv4 plugin silently used IPv6")
	}
}

func TestAutodiscoverFindsEWSInLaterAndNestedProtocols(t *testing.T) {
	good := autodiscoverSettingsFixture()
	accountStart := "<Action>settings</Action>"
	later := strings.Replace(good, accountStart, accountStart+"<Protocol><Type>WEB</Type><External><OWAUrl>https://owa.example.test/owa/</OWAUrl></External></Protocol>", 1)
	if err := validateAutodiscoverResponse([]byte(later)); err != nil {
		t.Fatal(err)
	}
	nested := strings.Replace(good, "<Protocol><Type>EXCH</Type>", "<Protocol><Type>WEB</Type><External><Protocol><Type>EXPR</Type>", 1)
	nested = strings.Replace(nested, "</Protocol>", "</Protocol></External></Protocol>", 1)
	if err := validateAutodiscoverResponse([]byte(nested)); err != nil {
		t.Fatal(err)
	}
	owaOnly := strings.ReplaceAll(strings.ReplaceAll(good, "EXCH", "WEB"), "ASUrl", "OWAUrl")
	if validateAutodiscoverResponse([]byte(owaOnly)) == nil {
		t.Fatal("OWA alone must not prove EWS discovery")
	}
}
